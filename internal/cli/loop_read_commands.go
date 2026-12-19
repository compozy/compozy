package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/spf13/cobra"
)

const (
	loopRunNotFoundCode = "loop_run_not_found"
	loopRoundLabel      = "round"
)

type loopFollowPayloadError struct {
	cause error
}

func (e *loopFollowPayloadError) Error() string {
	return e.cause.Error()
}

func (e *loopFollowPayloadError) Unwrap() error {
	return e.cause
}

func normalizeLoopReadError(runID string, err error) error {
	if err == nil {
		return nil
	}
	apiErr, apiErrOK := errors.AsType[*daemonAPIError](err)
	if !apiErrOK {
		return err
	}
	switch strings.TrimSpace(apiErr.payload.Code) {
	case loopRunNotFoundCode:
		return withCommandExitCode(1, cliErrorf("loop run %q not found", strings.TrimSpace(runID)))
	case looppkg.ErrTimelinePositionBeyondHead.Error():
		return withCommandExitCode(1, loopTimelinePositionError(strings.TrimSpace(apiErr.payload.Error)))
	default:
		return err
	}
}

func loopReadClient(cmd *cobra.Command, deps commandDeps, workspaceRef string) (loopRunReadClient, string, error) {
	client, workspaceID, err := loopClientAndWorkspace(cmd, deps, workspaceRef)
	if err != nil {
		return nil, "", err
	}
	reads, ok := client.(loopRunReadClient)
	if !ok {
		return nil, "", cliErrorf("cli: daemon client does not support loop run reads")
	}
	return reads, workspaceID, nil
}

func newLoopWhyCommand(deps commandDeps) *cobra.Command {
	var workspaceRef string
	cmd := &cobra.Command{
		Use:   "why <run>",
		Short: "Explain one Loop run",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runID := strings.TrimSpace(args[0])
			client, workspaceID, err := loopReadClient(cmd, deps, workspaceRef)
			if err != nil {
				return err
			}
			response, err := client.GetLoopRunBriefing(
				cmd.Context(), workspaceID, runID,
			)
			if err != nil {
				return normalizeLoopReadError(runID, err)
			}
			return writeCommandOutput(cmd, loopWhyOutputBundle(response))
		},
	}
	cmd.Flags().StringVar(&workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	return cmd
}

func newLoopEventsCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, view string
	var after int64
	var limit int
	var follow bool
	cmd := &cobra.Command{
		Use:   "events <run>",
		Short: "Read one Loop run timeline",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if after < 0 {
				return withCommandExitCode(2, cliErrorf("--after must be nonnegative"))
			}
			if err := validateLoopPageLimit(
				limit,
				cmd.Flags().Changed("limit"),
				loopRunReadPageLimitMax,
			); err != nil {
				return err
			}
			if view != string(looppkg.TimelineViewNotable) && view != string(looppkg.TimelineViewAll) {
				return withCommandExitCode(2, cliErrorf("--view must be notable or all"))
			}
			client, workspaceID, err := loopReadClient(cmd, deps, workspaceRef)
			if err != nil {
				return err
			}
			runID := strings.TrimSpace(args[0])
			page, entries, err := loadLoopTimeline(cmd, client, workspaceID, runID, view, after, limit, follow)
			if err != nil {
				return normalizeLoopReadError(runID, err)
			}
			if err := writeCommandOutput(cmd, loopEventsOutputBundle(page, entries)); err != nil {
				return err
			}
			if !follow {
				return nil
			}
			briefing, err := client.GetLoopRunBriefing(cmd.Context(), workspaceID, runID)
			if err != nil {
				return normalizeLoopReadError(runID, err)
			}
			if terminalLoopStatus(string(briefing.Status)) {
				_, err = drainLoopTimeline(cmd, client, workspaceID, runID, view, page.HeadSeq)
				return normalizeLoopReadError(runID, err)
			}
			return normalizeLoopReadError(
				runID,
				followLoopEvents(cmd, client, workspaceID, runID, view, page.HeadSeq),
			)
		},
	}
	cmd.Flags().StringVar(&workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	cmd.Flags().Int64Var(&after, "after", 0, "Resume after this run sequence")
	cmd.Flags().IntVar(&limit, "limit", 0, "Page size from 1 to 500; defaults to 50")
	cmd.Flags().BoolVar(&follow, "follow", false, "Follow new events until the run is terminal")
	cmd.Flags().StringVar(&view, "view", string(looppkg.TimelineViewNotable), "View: notable or all")
	return cmd
}

func loadLoopTimeline(
	cmd *cobra.Command,
	client loopRunReadClient,
	workspaceID, runID, view string,
	after int64,
	limit int,
	drainPages bool,
) (contract.LoopTimelineResponse, []looppkg.TimelineEntry, error) {
	query := LoopTimelineQuery{View: view, After: after, Limit: limit}
	page, err := client.GetLoopRunTimeline(cmd.Context(), workspaceID, runID, query)
	if err != nil {
		return contract.LoopTimelineResponse{}, nil, err
	}
	entries := append([]looppkg.TimelineEntry(nil), page.Entries...)
	if after > 0 || drainPages {
		for page.NextCursor != "" {
			query.Cursor = page.NextCursor
			page, err = client.GetLoopRunTimeline(cmd.Context(), workspaceID, runID, query)
			if err != nil {
				return contract.LoopTimelineResponse{}, nil, err
			}
			entries = append(entries, page.Entries...)
		}
	}
	sortTimelineEntries(entries)
	page.Entries = entries
	page.NextCursor = ""
	return page, entries, nil
}

func sortTimelineEntries(entries []looppkg.TimelineEntry) {
	slices.SortStableFunc(entries, func(left, right looppkg.TimelineEntry) int {
		return cmp.Compare(left.Seq, right.Seq)
	})
}

func followLoopEvents(
	cmd *cobra.Command,
	client loopRunReadClient,
	workspaceID, runID, view string,
	after int64,
) error {
	lastSequence := after
	for {
		streamErr := streamLoopEventsOnce(cmd, client, workspaceID, runID, view, &lastSequence)
		terminalObserved := errors.Is(streamErr, errStopSSE)
		if payloadErr, ok := errors.AsType[*loopFollowPayloadError](streamErr); ok {
			return payloadErr
		}
		if cmd.Context().Err() != nil {
			return cmd.Context().Err()
		}
		if !terminalObserved {
			briefing, err := client.GetLoopRunBriefing(cmd.Context(), workspaceID, runID)
			if err != nil {
				return err
			}
			terminalObserved = terminalLoopStatus(string(briefing.Status))
		}
		var err error
		lastSequence, err = drainLoopTimeline(cmd, client, workspaceID, runID, view, lastSequence)
		if err != nil {
			return err
		}
		if terminalObserved {
			return nil
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-cmd.Context().Done():
			if !timer.Stop() {
				<-timer.C
			}
			return cmd.Context().Err()
		case <-timer.C:
		}
	}
}

func drainLoopTimeline(
	cmd *cobra.Command,
	client loopRunReadClient,
	workspaceID, runID, view string,
	after int64,
) (int64, error) {
	page, entries, err := loadLoopTimeline(cmd, client, workspaceID, runID, view, after, 500, true)
	if err != nil {
		return after, err
	}
	lastSequence := after
	for _, entry := range entries {
		if entry.Seq <= lastSequence {
			continue
		}
		if err := writeFollowTimelineEntry(cmd, entry); err != nil {
			return lastSequence, err
		}
		lastSequence = entry.Seq
	}
	if page.HeadSeq > lastSequence {
		lastSequence = page.HeadSeq
	}
	return lastSequence, nil
}

func streamLoopEventsOnce(
	cmd *cobra.Command,
	client loopRunReadClient,
	workspaceID, runID, view string,
	lastSequence *int64,
) error {
	var callbackErr error
	buffer := loopFollowTimelineBuffer{}
	streamErr := client.StreamLoopRunEvents(
		cmd.Context(),
		workspaceID,
		runID,
		*lastSequence,
		func(event SSEEvent) (err error) {
			defer func() {
				if err != nil && !errors.Is(err, errStopSSE) {
					callbackErr = err
				}
			}()
			var payload contract.LoopRunEventPayload
			if err := json.Unmarshal(event.Data, &payload); err != nil {
				return wrapCLIError("cli: decode loop event", err)
			}
			if payload.Seq <= *lastSequence {
				return nil
			}
			entry, err := looppkg.ProjectTimelineEvent(looppkg.RunEvent{
				ID:          payload.ID,
				LoopRunID:   looppkg.RunID(payload.LoopRunID),
				WorkspaceID: looppkg.WorkspaceID(payload.WorkspaceID),
				Seq:         payload.Seq,
				Kind:        string(payload.Kind),
				Payload:     payload.Payload,
				At:          payload.At,
			}, looppkg.TimelineView(view))
			if err != nil {
				return err
			}
			if entry != nil {
				for _, ready := range buffer.Push(*entry) {
					if err := writeFollowTimelineEntry(cmd, ready); err != nil {
						return err
					}
				}
			}
			*lastSequence = payload.Seq
			if payload.Kind == contract.LoopRunEventStatusChanged {
				var state struct {
					Status string `json:"status"`
				}
				if err := json.Unmarshal(payload.Payload, &state); err != nil {
					return wrapCLIError("cli: decode loop terminal status", err)
				}
				if terminalLoopStatus(state.Status) {
					return errStopSSE
				}
			}
			return nil
		},
	)
	if pending, ok := buffer.Flush(); ok && callbackErr == nil {
		if err := writeFollowTimelineEntry(cmd, pending); err != nil {
			callbackErr = err
		}
	}
	if callbackErr != nil {
		return &loopFollowPayloadError{cause: callbackErr}
	}
	return streamErr
}

func writeFollowTimelineEntry(cmd *cobra.Command, entry looppkg.TimelineEntry) error {
	mode, err := resolveOutputFormat(cmd)
	if err != nil {
		return err
	}
	if mode == OutputJSON || mode == OutputJSONL {
		return writeJSONLineWithoutWorkspaceResolution(cmd, entry)
	}
	return writeRawCommandOutput(cmd, strings.Join(mode.loopEventRow(entry), "\t"))
}

func terminalLoopStatus(status string) bool {
	switch status {
	case string(looppkg.StatusDone),
		string(looppkg.StatusNoOp),
		string(looppkg.StatusBlocked),
		string(looppkg.StatusFailed),
		string(looppkg.StatusExhausted),
		string(looppkg.StatusStalled),
		string(looppkg.StatusCanceled):
		return true
	default:
		return false
	}
}
