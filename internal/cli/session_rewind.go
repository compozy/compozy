package cli

import (
	"errors"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

type rewindFlags struct {
	request                     SessionRewindRequest
	preview                     bool
	filesLimit                  int
	filesCursor                 string
	epoch, generation, sequence int64
	confirm                     bool
}

func newSessionRewindCommand(deps commandDeps) *cobra.Command {
	var f rewindFlags
	cmd := &cobra.Command{
		Use: "rewind <session-id>", Short: "Rewind a session before a user message", Args: exactOneNonBlankArg(),
		PreRunE: func(cmd *cobra.Command, _ []string) error { return f.validate(cmd, deps) },
		RunE:    func(cmd *cobra.Command, args []string) error { return f.execute(cmd, deps, args[0]) },
	}
	flags := cmd.Flags()
	flags.StringVar(&f.request.MessageID, "message-id", "", "Durable user message to rewind before")
	flags.StringVar(&f.request.IdempotencyKey, "idempotency-key", "", "Stable retry key")
	flags.Int64Var(&f.epoch, "expected-epoch", 0, "Transcript epoch from the preview")
	flags.Int64Var(&f.generation, "expected-generation", 0, "Transcript generation from the preview")
	flags.Int64Var(&f.sequence, "expected-max-sequence", 0, "Maximum event sequence from the preview")
	flags.BoolVar(&f.preview, "preview", false, "Show the effect of the rewind without changes")
	flags.BoolVar(&f.request.RestoreFiles, "restore-files", false, "Restore the checkout to the selected checkpoint")
	flags.StringVar(
		&f.request.ExpectedRestorePlanDigest,
		"restore-plan-digest",
		"",
		"Restore plan digest from the preview",
	)
	flags.BoolVar(
		&f.request.StopIfRunning,
		"stop-if-running",
		false,
		"Stop the specified active turn before the rewind",
	)
	flags.StringVar(&f.request.ExpectedTurnID, "expected-turn-id", "", "Active turn ID from the preview")
	flags.IntVar(&f.filesLimit, "files-limit", 200, "Maximum files per preview page (1 to 500)")
	flags.StringVar(&f.filesCursor, "files-cursor", "", "File cursor from the previous preview page")
	return cmd
}

func (f *rewindFlags) validate(cmd *cobra.Command, deps commandDeps) error {
	if err := validateCheckpointOutput(cmd); err != nil {
		return err
	}
	r := &f.request
	r.MessageID = strings.TrimSpace(r.MessageID)
	r.IdempotencyKey = strings.TrimSpace(r.IdempotencyKey)
	r.ExpectedTurnID = strings.TrimSpace(r.ExpectedTurnID)
	r.ExpectedRestorePlanDigest = strings.TrimSpace(r.ExpectedRestorePlanDigest)
	switch {
	case r.MessageID == "":
		return errors.New("cli: --message-id is required")
	case f.epoch < 0 || f.generation < 0 || f.sequence < 0:
		return errors.New("cli: rewind transcript fences cannot be negative")
	case f.filesLimit < 1 || f.filesLimit > 500:
		return withCommandExitCode(65, errors.New("cli: --files-limit must be between 1 and 500"))
	case f.preview:
		return nil
	case f.filesCursor != "":
		return withCommandExitCode(65, errors.New("cli: --files-cursor requires --preview"))
	}
	return f.requireConfirmation(cmd, deps)
}

func (f *rewindFlags) requireConfirmation(cmd *cobra.Command, deps commandDeps) error {
	r := &f.request
	count := 0
	for _, key := range []string{"expected-epoch", "expected-generation", "expected-max-sequence"} {
		if cmd.Flags().Changed(key) {
			count++
		}
	}
	if count == 3 {
		r.ExpectedEpoch, r.ExpectedGeneration, r.ExpectedMaxSequence = &f.epoch, &f.generation, &f.sequence
	}
	needTurn := r.StopIfRunning && r.ExpectedTurnID == ""
	needPlan := r.RestoreFiles && (r.ExpectedRestorePlanDigest == "" || count != 3 || r.IdempotencyKey == "")
	f.confirm = needPlan || needTurn
	if f.confirm && (deps.inputIsTerminal == nil || !deps.inputIsTerminal(cmd.InOrStdin())) {
		if needTurn {
			return withCommandExitCode(
				65,
				errors.New(
					"cli: run --preview and supply --expected-turn-id with --stop-if-running (rewind_expected_turn_required)",
				),
			)
		}
		return withCommandExitCode(
			65,
			errors.New(
				"cli: run --preview first. Supply --expected-epoch, --expected-generation, "+
					"--expected-max-sequence, --restore-plan-digest and a stable --idempotency-key",
			),
		)
	}
	if !f.confirm && count != 0 && count != 3 {
		return errors.New("cli: set all transcript fence flags together or omit all three")
	}
	if r.IdempotencyKey == "" {
		key, err := store.NewID("idem")
		if err != nil {
			return err
		}
		r.IdempotencyKey = key
	}
	return nil
}

func (f *rewindFlags) execute(cmd *cobra.Command, deps commandDeps, id string) error {
	if f.preview || f.confirm {
		client, err := checkpointClient(deps)
		if err != nil {
			return err
		}
		req := contract.SessionRewindPreviewRequest{
			MessageID:   f.request.MessageID,
			FilesLimit:  f.filesLimit,
			FilesCursor: f.filesCursor,
		}
		preview, err := client.PreviewSessionRewind(cmd.Context(), id, req)
		if err != nil {
			return err
		}
		if f.preview {
			return writeCommandOutput(cmd, rewindPreviewBundle(preview))
		}
		if err := f.confirmPreview(cmd, client, id, req, preview); err != nil {
			return err
		}
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	if f.request.ExpectedEpoch == nil {
		transcript, err := client.GetSessionTranscript(cmd.Context(), id)
		if err != nil {
			return err
		}
		f.request.ExpectedEpoch = &transcript.Epoch
		f.request.ExpectedGeneration = &transcript.Generation
		f.request.ExpectedMaxSequence = &transcript.MaxSequence
	}
	result, err := client.RewindSession(cmd.Context(), id, f.request)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, sessionRewindBundle(&result))
}

func sessionRewindBundle(record *SessionRewindRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			restored := strconv.Itoa(len(record.Rewind.RestoredFiles))
			if record.Rewind.FilesRestored && record.Rewind.RestoredFiles == nil {
				restored = "Yes (details unavailable)"
			}
			return renderHumanSection("Session Rewind", []keyValue{
				{Label: sessionSessionValue, Value: stringOrDash(record.Session.ID)},
				{Label: authoredContextMessageValue, Value: stringOrDash(record.Rewind.TargetMessageID)},
				{Label: "Archived events", Value: strconv.FormatInt(record.Rewind.ArchivedEvents, 10)},
				{Label: "Discarded turns", Value: strconv.FormatInt(record.Rewind.DiscardedTurns, 10)},
				{Label: "Discarded messages", Value: strconv.FormatInt(record.Rewind.DiscardedMessages, 10)},
				{Label: "Stopped active turn", Value: strconv.FormatBool(record.Rewind.StoppedActiveTurn)},
				{Label: "Restored files", Value: restored},
				{Label: "Replayed", Value: strconv.FormatBool(record.Rewind.Replayed)},
				{Label: "Draft", Value: stringOrDash(record.Rewind.DraftText)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("session_rewind", []string{
				sessionSessionIDKey,
				"target_message_id",
				"archived_event_count",
				"draft_text",
				"discarded_turns",
				"discarded_messages",
				"stopped_active_turn",
				"files_restored",
				cliReplayedKey,
			}, []string{
				record.Session.ID,
				record.Rewind.TargetMessageID,
				strconv.FormatInt(record.Rewind.ArchivedEvents, 10),
				record.Rewind.DraftText,
				strconv.FormatInt(
					record.Rewind.DiscardedTurns,
					10,
				),
				strconv.FormatInt(record.Rewind.DiscardedMessages, 10),
				strconv.FormatBool(record.Rewind.StoppedActiveTurn),
				strconv.FormatBool(record.Rewind.FilesRestored),
				strconv.FormatBool(record.Rewind.Replayed),
			}), nil
		},
	}
}
