package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/profiling"
	"github.com/spf13/cobra"
)

type daemonProfileClient interface {
	CaptureDaemonProfile(context.Context, string, int, io.Writer) error
}

var _ daemonProfileClient = (*daemonClient)(nil)

func newDaemonProfileCommand(deps commandDeps) *cobra.Command {
	var file string
	var seconds int
	cmd := &cobra.Command{
		Use:   "profile <kind>",
		Short: "Capture a runtime profile over the local daemon socket (experimental)",
		Long: `Capture cpu, heap, allocs, goroutine, goroutineleak, mutex, block or threadcreate as a raw .pprof file.
Use trace to save an execution trace for go tool trace.
Only the local socket supports captures. CPU, mutex, block and trace accept 1–120 seconds.
Mutex/block sampling is enabled only during the capture. Profiles contain runtime stacks,
counts and ID labels, without prompt or file contents. Concurrent CPU captures return
profile_busy. Snapshot profiles reject --seconds. Inspect with go tool pprof; use -tags
to list labels and -tagfocus session_id=<id> to select one active session.`,
		Example: `  compozy daemon profile cpu --seconds 30 --file cpu.pprof
  compozy daemon profile heap --file heap.pprof
  compozy daemon profile trace --seconds 5 --file execution.trace
  compozy daemon profile list -o json
  go tool pprof -top cpu.pprof
  go tool pprof -http :0 cpu.pprof
  go tool pprof -tagfocus session_id=sess-example cpu.pprof`,
		Args: cobra.ExactArgs(1),
		ValidArgs: []string{
			"cpu",
			"heap",
			"allocs",
			"goroutine",
			"goroutineleak",
			"mutex",
			"block",
			"threadcreate",
			"trace",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := profiling.Validate(args[0], seconds); err != nil {
				return daemonProfileFailure(err, args[0])
			}
			if cmd.Flags().Changed("seconds") && !profiling.Windowed(args[0]) {
				return cliErrorf("cli: --seconds applies only to cpu, mutex, block and trace")
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			profiler, ok := client.(daemonProfileClient)
			if !ok {
				return cliErrorf("cli: daemon client does not support profiling")
			}
			if err := writeDaemonProfile(cmd.Context(), profiler, args[0], seconds, file); err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{
				human:     func() (string, error) { return humanLabel("Profile saved to ") + file + "\n", nil },
				jsonValue: map[string]string{cliKindKey: args[0], "path": file},
			})
		},
	}
	cmd.Flags().
		IntVar(&seconds, "seconds", profiling.DefaultSeconds, "Capture duration for cpu, mutex, block and trace (1–120 seconds)")
	cmd.Flags().StringVar(&file, "file", "", "Destination .pprof or .trace file (required)")
	mustMarkFlagRequired(cmd, "file")
	cmd.AddCommand(newProfileListCommand(deps))
	return cmd
}

func writeDaemonProfile(
	ctx context.Context,
	client daemonProfileClient,
	kind string,
	seconds int,
	path string,
) (err error) {
	file, err := os.CreateTemp(filepath.Dir(path), ".profile-*.pprof")
	if err != nil {
		return wrapCLIError("cli: create profile file", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && !errors.Is(closeErr, os.ErrClosed) {
			err = errors.Join(err, closeErr)
		}
		if removeErr := os.Remove(file.Name()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	if err := client.CaptureDaemonProfile(ctx, kind, seconds, file); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return wrapCLIError("cli: save profile", err)
	}
	return nil
}

func (c *daemonClient) CaptureDaemonProfile(ctx context.Context, kind string, seconds int, dst io.Writer) (err error) {
	if c.target.kind != clientTargetLocal || c.target.computerID != "" {
		return cliErrorf("cli: profiling requires a local Unix socket connection")
	}
	if err := profiling.Validate(kind, seconds); err != nil {
		return daemonProfileFailure(err, kind)
	}
	query := url.Values{}
	if profiling.Windowed(kind) {
		query.Set("seconds", strconv.Itoa(seconds))
	}
	client := *c.httpClient
	client.Timeout = time.Duration(profiling.MaxSeconds+10) * time.Second
	response, err := c.doRequestWithReaderAndClient(ctx, clientReaderRequest{
		Method: http.MethodGet, Path: "/api/daemon/profile/" + url.PathEscape(kind), Query: query, Client: &client,
	})
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(
			err,
			drainResponseBody(http.MethodGet, "/api/daemon/profile", response.Body),
			response.Body.Close(),
		)
	}()
	if response.StatusCode != http.StatusOK {
		return daemonProfileFailure(readAPIError(response), kind)
	}
	_, err = io.Copy(dst, response.Body)
	return err
}

func daemonProfileFailure(err error, kind string) error {
	if err == nil || !usePortuguese() {
		return err
	}
	if !errors.Is(err, profiling.ErrInvalid) {
		failure, ok := errors.AsType[*daemonAPIError](err)
		if !ok {
			return err
		}
		switch failure.payload.Code {
		case "daemon_profile_invalid", "profile_busy", "profile_failed":
		default:
			return err
		}
	}
	message := err.Error()
	return &cliContextError{cause: err, render: func(format OutputFormat) string {
		if format != OutputHuman {
			return message
		}
		const unknown = "profiling: invalid capture: unknown profile kind %q"
		const duration = "profiling: invalid capture: seconds must be between 1 and %d"
		switch message {
		case fmt.Sprintf(unknown, kind):
			return fmt.Sprintf(format.label(unknown), kind)
		case fmt.Sprintf(duration, profiling.MaxSeconds):
			return fmt.Sprintf(format.label(duration), profiling.MaxSeconds)
		case "profiling: cannot save execution trace",
			"profiling: capture exceeds the size limit",
			"profiling: cannot decode runtime profile":
			return format.label(message)
		case "seconds requires an integer from 1 to 120 and a cpu, mutex, block or trace profile":
			return format.label(message)
		}
		if detail, ok := strings.CutPrefix(message, profiling.ErrBusy.Error()); ok {
			return format.label(profiling.ErrBusy.Error()) + detail
		}
		if detail, ok := strings.CutPrefix(message, "profiling: write "+kind+": "); ok {
			return fmt.Sprintf(format.label("profiling: write %s: "), kind) + detail
		}
		return message
	}}
}
