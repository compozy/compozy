package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/spf13/cobra"
)

type SessionSideClient interface {
	OpenSessionSide(context.Context, SessionDeriveTarget, contract.OpenSessionSideRequest) (SessionDeriveRecord, error)
	ListSessionSides(context.Context, string, bool) (contract.SessionSidesResponse, error)
}

var _ SessionSideClient = (*daemonClient)(nil)

func newSessionSideCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "side", Short: "Open, list, promote and delete side chats"}
	cmd.AddCommand(newSessionSideOpenCommand(deps), newSessionSideListCommand(deps),
		newSessionSideLifecycleCommand(deps, "promote"), newSessionSideLifecycleCommand(deps, "delete"))
	return cmd
}

func newSessionSideOpenCommand(deps commandDeps) *cobra.Command {
	var name, key string
	var flags sessionContinueFlags
	var files []string
	cmd := &cobra.Command{
		Use: "open <session-id> [message...]", Short: "Ask a side question without interrupting the session",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			sideClient, ok := client.(SessionSideClient)
			if !ok {
				return errors.New(commandLabel(cmd, "cli: side chats are unavailable"))
			}
			identity, err := deriveIdempotencyKey(key)
			if err != nil {
				return err
			}
			var epoch, generation, maxSequence *int64
			target, err := resolveSessionDeriveTarget(cmd, deps, client, args[0], &epoch, &generation, &maxSequence)
			if err != nil {
				return err
			}
			request := contract.OpenSessionSideRequest{
				AgentName: strings.TrimSpace(flags.agent),
				Message: strings.TrimSpace(
					strings.Join(args[1:], " "),
				),
				Name:           strings.TrimSpace(name),
				IdempotencyKey: identity,
			}
			for _, flag := range sessionContinueRuntimeFlags {
				if !cmd.Flags().Changed(flag) {
					continue
				}
				runtime, err := sessionContinueRuntime(cmd, &flags)
				if err != nil {
					return err
				}
				request.Runtime = new(contract.SideRuntimeOverrideInput(*runtime))
				break
			}
			request.Attachments, err = sideOpenAttachments(
				cmd.Context(),
				client,
				target.SessionID,
				files,
				strings.TrimSpace(key) != "",
			)
			if err != nil {
				return err
			}
			if request.Message == "" && len(request.Attachments) == 0 {
				return newCLIUsageError("Write a question for the side chat.")
			}
			response, err := sideClient.OpenSessionSide(cmd.Context(), target, request)
			if err != nil {
				return sessionSideFailure(cmd, err, identity, strings.TrimSpace(key) == "")
			}
			bundle := sessionDeriveBundle(&response)
			bundle.human = func() (string, error) {
				d := response.Derived
				return sideOpenedText(d.ChildSessionID, d.SourceSessionID, d.Seed, d.SourceTurnInProgress), nil
			}
			return writeCommandOutput(cmd, bundle)
		},
	}
	bindSideRuntimeFlags(cmd, &flags)
	cmd.Flags().StringArrayVar(&files, "attachment", nil, "Source attachment ID or local file path (repeatable)")
	cmd.Flags().StringVar(&name, "name", "", "Title instead of the automatic title")
	cmd.Flags().StringVar(&key, "idempotency-key", "", "Stable retry key (generated when omitted)")
	return cmd
}

func sideOpenAttachments(
	ctx context.Context,
	client DaemonClient,
	sourceID string,
	files []string,
	keyed bool,
) ([]string, error) {
	var ids []string
	var checked, replayOnly bool
	for _, raw := range files {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if id, err := attachments.ParseAttachmentID(value); err == nil {
			ids = append(ids, id)
			continue
		}
		if keyed && !checked {
			// A replaced source can replay its receipt but cannot accept uploads.
			source, err := client.GetSessionForRouting(ctx, sourceID)
			replayOnly = source.ReplacedBySessionID != "" || isDaemonNotFound(err) || sideSourceReplaced(err)
			checked = true
		}
		if !replayOnly {
			upload, err := client.UploadSessionAttachment(ctx, sourceID, value)
			if err == nil {
				ids = append(ids, upload.ID)
				continue
			}
			if !keyed || !sideSourceReplaced(err) {
				return nil, err
			}
			replayOnly = true
		}
		id, err := sideReplayAttachmentID(ctx, value)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func sideSourceReplaced(err error) bool {
	api, ok := errors.AsType[*daemonAPIError](err)
	return ok && api.payload.Code == "session_replaced"
}

// The upload store identifies source attachments by their SHA-256 digest.
// Reconstruct the same request without mutating the replaced source.
func sideReplayAttachmentID(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", wrapCLIError("cli: replay side attachment", err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", wrapCLIError("cli: resolve side attachment", err)
	}
	if err := ctx.Err(); err != nil {
		return "", wrapCLIError("cli: replay side attachment", err)
	}
	file, err := fileutil.OpenRegularFile(resolved)
	if err != nil {
		return "", wrapCLIError("cli: open side attachment", err)
	}
	info, err := file.Stat()
	if err != nil {
		return "", errors.Join(err, file.Close())
	}
	hash := sha256.New()
	_, err = io.CopyN(hash, sideReplayReader{ctx: ctx, file: file}, info.Size())
	if err := errors.Join(err, file.Close()); err != nil {
		return "", wrapCLIError("cli: read side attachment", err)
	}
	return fmt.Sprintf("att_%x", hash.Sum(nil)), nil
}

type sideReplayReader struct {
	ctx  context.Context
	file io.Reader
}

func (r sideReplayReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(p)
}

func bindSideRuntimeFlags(cmd *cobra.Command, flags *sessionContinueFlags) {
	cmd.Flags().StringVar(&flags.agent, "agent", "", "Agent for the side chat")
	cmd.Flags().StringVar(&flags.provider, "provider", "", "Provider for the side chat")
	cmd.Flags().StringVar(&flags.model, "model", "", "Model for the side chat")
	cmd.Flags().StringVar(&flags.reasoningEffort, "reasoning-effort", "", "Reasoning effort for the side chat")
	cmd.Flags().StringVar(&flags.speed, agentSpeedField, "", "Speed for the side chat (normal|fast)")
	cmd.Flags().StringArrayVar(&flags.acpOptions, "acp-option", nil, "ACP config option as id=value (repeatable)")
}

func newSessionSideListCommand(deps commandDeps) *cobra.Command {
	var archived bool
	cmd := &cobra.Command{Use: sessionIDListUsage, Short: "List a session's side chats", Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			sideClient, ok := client.(SessionSideClient)
			if !ok {
				return errors.New(commandLabel(cmd, "cli: side chats are unavailable"))
			}
			response, err := sideClient.ListSessionSides(cmd.Context(), args[0], archived)
			if err != nil {
				return sessionSideFailure(cmd, err, "", false)
			}
			return writeCommandOutput(cmd, sessionSidesBundle(args[0], response, deps.now))
		},
	}
	cmd.Flags().BoolVar(&archived, "archived", false, "Include closed side chats")
	return cmd
}

func sideOpenedText(id, source, seed string, inProgress bool) string {
	location := ""
	if source != "" {
		location = fmt.Sprintf(humanLabel(" on %s"), source)
	}
	progress := ""
	if inProgress {
		progress = humanLabel(", main turn in progress")
	}
	return fmt.Sprintf(humanLabel("Opened side chat %s%s (seed: %s%s)."), id, location, humanLabel(seed), progress)
}

func sessionSidesBundle(source string, response contract.SessionSidesResponse, now func() time.Time) outputBundle {
	if response.Sides == nil {
		response.Sides = []contract.SessionSideItemPayload{}
	}
	return outputBundle{jsonValue: response,
		human: func() (string, error) {
			if len(response.Sides) == 0 {
				return fmt.Sprintf(humanLabel("No side chats on %s."), source), nil
			}
			rows := make([][]string, 0, len(response.Sides))
			for _, side := range response.Sides {
				rows = append(
					rows,
					[]string{
						side.ID,
						side.Name,
						side.AgentName,
						humanSessionState(side.State),
						humanSessionState(side.Badge),
						formatAge(now, side.UpdatedAt),
					},
				)
			}
			return renderHumanTable(
				"Side chats",
				[]string{"ID", cliTitleHeader, "AGENT", cliStateHeader, "BADGE", cliUpdatedHeader},
				rows,
			), nil
		},
		toon: func() (string, error) {
			rows := make([][]string, 0, len(response.Sides))
			for _, side := range response.Sides {
				rows = append(rows, []string{side.ID, side.Name, side.State})
			}
			return renderToonArray("sides", []string{"id", automationNameKey, cliOutputStateKey}, rows), nil
		},
	}
}

func sessionSideFailure(cmd *cobra.Command, err error, key string, generated bool) error {
	failure := err
	childID := ""
	if derived, ok := errors.AsType[*sessionDeriveAPIError](err); ok {
		childID = derived.payload.ChildSessionID
		failure = sessionDeriveCommandFailure(cmd, err, key)
	} else if api, ok := errors.AsType[*daemonAPIError](err); ok && api.payload.Code != "" {
		failure = &sessionDeriveCommandError{message: api.payload.Error + " (" + api.payload.Code + ")", err: err}
	}
	if generated && childID == "" {
		return &sessionDeriveCommandError{
			message: failure.Error() + fmt.Sprintf(
				commandLabel(cmd, "\nretry with --idempotency-key %s to reuse the same side chat request"),
				key,
			),
			err: failure,
		}
	}
	return failure
}

func (c *daemonClient) OpenSessionSide(
	ctx context.Context, target SessionDeriveTarget, request contract.OpenSessionSideRequest,
) (SessionDeriveRecord, error) {
	return c.deriveSession(ctx, target, "/sides", request)
}

func (c *daemonClient) ListSessionSides(
	ctx context.Context,
	id string,
	archived bool,
) (contract.SessionSidesResponse, error) {
	path, err := c.sessionScopedPath(ctx, id, "/sides")
	if err != nil {
		return contract.SessionSidesResponse{}, wrapCLIError("cli: resolve side list scope", err)
	}
	return c.listSessionSidesAt(ctx, path, archived)
}

func (c *daemonClient) listSessionSidesAt(
	ctx context.Context, path string, archived bool,
) (contract.SessionSidesResponse, error) {
	var response contract.SessionSidesResponse
	query := url.Values{}
	if archived {
		query.Set("archived", "true")
	}
	err := c.doJSON(ctx, http.MethodGet, path, query, nil, &response)
	if err != nil {
		return contract.SessionSidesResponse{}, wrapCLIError("cli: list side chats", err)
	}
	return response, nil
}
