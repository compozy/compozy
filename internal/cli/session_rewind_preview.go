package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func (f *rewindFlags) confirmPreview(
	cmd *cobra.Command,
	client sessionCheckpointClient,
	id string,
	req contract.SessionRewindPreviewRequest,
	p contract.SessionRewindPreviewResponse,
) error {
	r := &f.request
	if !r.StopIfRunning && p.ActiveTurnRunning {
		return errors.New("cli: the session has an active turn. Use --stop-if-running to stop it")
	}
	if p.ActiveTurnRunning {
		if p.ActiveTurnID == "" {
			return errors.New("cli: the preview has no active turn ID (rewind_expected_turn_required)")
		}
		if r.ExpectedTurnID != "" && r.ExpectedTurnID != p.ActiveTurnID {
			return errors.New("cli: the active turn changed (rewind_fence_conflict)")
		}
		r.ExpectedTurnID = p.ActiveTurnID
	} else {
		r.StopIfRunning = false
		r.ExpectedTurnID = ""
	}
	if cmd.Flags().Changed("expected-epoch") && f.epoch != p.TranscriptEpoch ||
		cmd.Flags().Changed("expected-generation") && f.generation != p.Generation ||
		cmd.Flags().Changed("expected-max-sequence") && f.sequence != p.MaxSequence {
		return errors.New("cli: the transcript changed (rewind_fence_conflict)")
	}
	r.ExpectedEpoch, r.ExpectedGeneration, r.ExpectedMaxSequence = &p.TranscriptEpoch, &p.Generation, &p.MaxSequence
	if r.RestoreFiles {
		if !p.FileRestoreEligible || p.RestorePlanDigest == "" {
			return fmt.Errorf("cli: file restore is unavailable (%s)%s", p.FileRestoreIneligibleReason,
				checkpointRecoveryHint(p.RecoveryCheckoutRoot, p.RecoveryToken))
		}
		if r.ExpectedRestorePlanDigest != "" && r.ExpectedRestorePlanDigest != p.RestorePlanDigest {
			return errors.New("cli: the plan changed (rewind_plan_changed)")
		}
		r.ExpectedRestorePlanDigest = p.RestorePlanDigest
		if err := completeRewindPreview(cmd, client, id, req, &p); err != nil {
			return err
		}
	} else {
		p.FilesToRestore = nil
		p.FilesNextCursor = ""
		p.RestorePlanDigest = ""
	}
	if _, err := fmt.Fprintf(
		cmd.ErrOrStderr(),
		"%s\n--idempotency-key %s\nApply this rewind? [y/N] ",
		rewindPreviewText(p),
		r.IdempotencyKey,
	); err != nil {
		return err
	}
	return readRewindConfirmation(cmd.Context(), cmd.InOrStdin())
}

func readRewindConfirmation(ctx context.Context, input io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	read := func(reader io.Reader) (string, error) {
		return "", readMoveConfirmation(bufio.NewReader(reader), "cli: rewind canceled")
	}
	var err error
	if file, ok := input.(*os.File); ok {
		// Interrupt terminal reads without closing the caller's stdin.
		_, err = readManualMCPAuthFileContext(ctx, file, read)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	if stream, ok := input.(io.ReadCloser); ok {
		closed := make(chan error, 1)
		stop := context.AfterFunc(ctx, func() { closed <- stream.Close() })
		_, err = read(stream)
		if !stop() {
			return errors.Join(ctx.Err(), <-closed)
		}
	} else {
		_, err = read(input)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func completeRewindPreview(
	cmd *cobra.Command,
	client sessionCheckpointClient,
	id string,
	req contract.SessionRewindPreviewRequest,
	p *contract.SessionRewindPreviewResponse,
) error {
	for p.FilesNextCursor != "" {
		req.FilesCursor = p.FilesNextCursor
		next, err := client.PreviewSessionRewind(cmd.Context(), id, req)
		if err != nil {
			return err
		}
		if next.RestorePlanDigest != p.RestorePlanDigest || next.TargetMessageID != p.TargetMessageID ||
			next.TranscriptEpoch != p.TranscriptEpoch || next.Generation != p.Generation || next.MaxSequence != p.MaxSequence ||
			next.ActiveTurnRunning != p.ActiveTurnRunning || next.ActiveTurnID != p.ActiveTurnID ||
			next.TotalFilesToRestore != p.TotalFilesToRestore || len(next.FilesToRestore) == 0 ||
			int64(len(p.FilesToRestore)+len(next.FilesToRestore)) > p.TotalFilesToRestore {
			return errors.New("cli: the plan changed during preview (rewind_plan_changed)")
		}
		p.FilesToRestore = append(p.FilesToRestore, next.FilesToRestore...)
		p.FilesNextCursor, p.FilesTruncated = next.FilesNextCursor, next.FilesTruncated
	}
	if p.FilesTruncated || int64(len(p.FilesToRestore)) != p.TotalFilesToRestore {
		return errors.New("cli: the file preview is incomplete")
	}
	return nil
}

func rewindPreviewText(p contract.SessionRewindPreviewResponse) string {
	var out strings.Builder
	fmt.Fprintf(
		&out,
		"Rewind before %s (%q)\nDiscard %d turns and %d messages.\n",
		p.TargetMessageID,
		checkpointPrompt(p.TargetPromptPreview, p.TargetAttachmentCount),
		p.DiscardedTurns,
		p.DiscardedMessages,
	)
	if p.PendingInputs > 0 {
		fmt.Fprintf(&out, "Pending inputs: %d\n", p.PendingInputs)
	}
	if p.HeadMoved {
		fmt.Fprintf(&out, "HEAD changed from %s to %s.\n", p.CheckpointHeadSHA, p.CurrentHeadSHA)
	}
	if p.FileRestoreIneligibleReason != "" {
		fmt.Fprintf(&out, "File restore unavailable: %s\n", p.FileRestoreIneligibleReason)
	}
	if hint := checkpointRecoveryHint(p.RecoveryCheckoutRoot, p.RecoveryToken); hint != "" {
		out.WriteString(hint + "\n")
	}
	for _, file := range p.FilesToRestore {
		fmt.Fprintf(&out, "%s %q (+%d -%d)\n", file.Action, file.Path, file.Insertions, file.Deletions)
	}
	if p.FilesNextCursor != "" {
		fmt.Fprintf(&out, "Next file cursor: %s\n", p.FilesNextCursor)
	}
	fmt.Fprintf(
		&out,
		"--expected-epoch %d --expected-generation %d --expected-max-sequence %d",
		p.TranscriptEpoch,
		p.Generation,
		p.MaxSequence,
	)
	if p.ActiveTurnRunning && p.ActiveTurnID != "" {
		fmt.Fprintf(&out, " --stop-if-running --expected-turn-id %s", p.ActiveTurnID)
	}
	if p.RestorePlanDigest != "" {
		fmt.Fprintf(&out, " --restore-files --restore-plan-digest %s", p.RestorePlanDigest)
	}
	return out.String()
}

func rewindPreviewBundle(p contract.SessionRewindPreviewResponse) outputBundle {
	return outputBundle{
		jsonValue: p,
		human:     func() (string, error) { return rewindPreviewText(p), nil },
		toon: func() (string, error) {
			fields := []string{
				"target_message_id",
				"transcript_epoch",
				"generation",
				"max_sequence",
				"discarded_turns",
				"discarded_messages",
				"active_turn_id",
				"restore_plan_digest",
				"recovery_checkout_root",
				"recovery_token",
				"files_next_cursor",
				"total_files_to_restore",
			}
			values := []string{
				p.TargetMessageID,
				strconv.FormatInt(p.TranscriptEpoch, 10),
				strconv.FormatInt(p.Generation, 10),
				strconv.FormatInt(p.MaxSequence, 10),
				strconv.FormatInt(
					p.DiscardedTurns,
					10,
				),
				strconv.FormatInt(p.DiscardedMessages, 10),
				p.ActiveTurnID,
				p.RestorePlanDigest,
				p.RecoveryCheckoutRoot,
				p.RecoveryToken,
				p.FilesNextCursor,
				strconv.FormatInt(p.TotalFilesToRestore, 10),
			}
			rows := make([][]string, 0, len(p.FilesToRestore))
			for _, file := range p.FilesToRestore {
				rows = append(
					rows,
					[]string{file.Path, file.Action, strconv.Itoa(file.Insertions), strconv.Itoa(file.Deletions)},
				)
			}
			return renderToonObject(
				"rewind_preview",
				fields,
				values,
			) + "\n" + renderToonArray(
				"files_to_restore",
				[]string{"path", "action", cliInsertionsKey, cliDeletionsKey},
				rows,
			), nil
		},
	}
}
