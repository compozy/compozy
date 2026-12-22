package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/demoseed"
)

func main() {
	os.Exit(exitCode())
}

func exitCode() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) (err error) {
	defaultHome, err := defaultDemoHome()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("demo-seed", flag.ContinueOnError)
	flags.SetOutput(stderr)
	homeDir := flags.String("home", defaultHome, "CompozyOS home to populate")
	replace := flags.Bool("replace", false, "replace only the existing Northstar Pay scenario")
	maxActive := flags.Int("recording-max-active", 40, "always-on instance limit for the recording preset")
	port := flags.Int("recording-port", 0, "configure the seeded home for recording on this HTTP port")
	jsonOutput := flags.Bool("json", false, "print the result as JSON")
	live := flags.Bool("live", false, "start the daemon on a seeded home and hold live session states until Ctrl-C")
	compozyBinary := flags.String("compozy", "bin/compozy", "compozy binary for --live")
	mockDriver := flags.String("mock-driver", "bin/acpmock-driver", "acpmock driver binary for --live")
	webDist := flags.String("web-dist", "web/dist", "built web bundle for --live")
	liveSwarmOn := flags.Bool(
		"live-swarm",
		true,
		"start the Swarm walkthrough in --live; its team also asks a question",
	)
	liveRearmDelay := flags.Duration(
		"live-rearm-delay", 0, "how long an answered --live state stays ended before it starts again",
	)
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("demo seed: parse flags: %w", err)
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("demo seed: unexpected arguments: %v", flags.Args())
	}

	if err := validateOptions(*maxActive, *port, *live, *liveRearmDelay); err != nil {
		return err
	}
	paths, err := config.ResolveHomePathsFrom(*homeDir)
	if err != nil {
		return fmt.Errorf("demo seed: resolve home: %w", err)
	}
	if *live {
		options, err := absoluteLiveOptions(paths.HomeDir, *compozyBinary, *mockDriver, *webDist)
		options.configFile = paths.ConfigFile
		if err != nil {
			return err
		}
		options.swarm, options.rearmDelay = *liveSwarmOn, *liveRearmDelay
		return runLive(ctx, options, stdout)
	}
	lock, err := daemon.AcquireLock(paths.DaemonLock, os.Getpid())
	if err != nil {
		if errors.Is(err, daemon.ErrAlreadyRunning) {
			return fmt.Errorf("demo seed: stop the daemon using %s before seeding: %w", paths.HomeDir, err)
		}
		return fmt.Errorf("demo seed: acquire daemon lock: %w", err)
	}
	defer func() {
		if releaseErr := lock.Release(); releaseErr != nil {
			err = errors.Join(err, fmt.Errorf("demo seed: release daemon lock: %w", releaseErr))
		}
	}()

	result, err := demoseed.Seed(ctx, demoseed.Options{HomeDir: paths.HomeDir, Replace: *replace})
	if err != nil {
		return err
	}
	if *port != 0 {
		if err := configureRecordingHome(ctx, paths, *port, *maxActive); err != nil {
			return err
		}
	}
	if *jsonOutput {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(result); err != nil {
			return fmt.Errorf("demo seed: encode result: %w", err)
		}
		return nil
	}
	return printResult(stdout, result)
}

func validateOptions(maxActive, port int, live bool, rearmDelay time.Duration) error {
	if maxActive <= 0 {
		return errors.New("demo seed: the recording instance limit must be positive")
	}
	if port < 0 || port > 65535 || (live && port != 0) {
		return errors.New("demo seed: use --recording-port with an offline seed and a port from 1 to 65535")
	}
	if rearmDelay < 0 {
		return errors.New("demo seed: --live-rearm-delay must not be negative")
	}
	return nil
}

func defaultDemoHome() (string, error) {
	homeDir, err := config.ResolveHomeDir()
	if err != nil {
		return "", fmt.Errorf("demo seed: resolve Compozy home: %w", err)
	}
	return homeDir, nil
}

func printResult(output io.Writer, result demoseed.Result) error {
	if _, err := fmt.Fprintf(
		output,
		"Northstar Pay workspace is ready.\n\nHome: %s\nDatabase: %s\nWorkspace: %s\n\n",
		result.HomeDir,
		result.DatabaseFile,
		result.WorkspaceName,
	); err != nil {
		return fmt.Errorf("demo seed: print result header: %w", err)
	}
	if _, err := fmt.Fprintln(output, "Suggested recording path:"); err != nil {
		return fmt.Errorf("demo seed: print recording path heading: %w", err)
	}
	for index, path := range result.SuggestedWebPath {
		if _, err := fmt.Fprintf(output, "  %d. %s\n", index+1, path); err != nil {
			return fmt.Errorf("demo seed: print recording path: %w", err)
		}
	}
	if _, err := fmt.Fprintf(
		output,
		"\nCreated %d agents, %d sessions, and %d loop executions.\n",
		result.Counts.Agents,
		result.Counts.Sessions,
		result.Counts.LoopExecutions,
	); err != nil {
		return fmt.Errorf("demo seed: print result summary: %w", err)
	}
	return nil
}

func absoluteLiveOptions(home, compozy, mockDriver, webDist string) (liveOptions, error) {
	options := liveOptions{home: home}
	for target, value := range map[*string]string{
		&options.compozy: compozy, &options.mockDriver: mockDriver, &options.webDist: webDist,
	} {
		absolute, err := filepath.Abs(value)
		if err != nil {
			return liveOptions{}, fmt.Errorf("demo seed: resolve %q: %w", value, err)
		}
		*target = absolute
	}
	return options, nil
}
