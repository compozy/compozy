import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { Pill } from "@compozy/ui";
import type { SessionCheckpointItem } from "../lib/session-rewind-types";

export function CheckpointRowFileStats({ checkpoint }: { checkpoint: SessionCheckpointItem }) {
  const locale = useLocale();

  if (checkpoint.fileState !== "ready") {
    return (
      <span className="text-eyebrow text-subtle">
        {m.session_dialogs_conversation_only({}, { locale })}
      </span>
    );
  }
  if (checkpoint.filesChanged <= 0) {
    return (
      <span className="text-eyebrow text-faint tabular-nums">
        {m.session_dialogs_0_files({}, { locale })}
      </span>
    );
  }
  const fileCountLabel =
    checkpoint.filesChanged === 1
      ? m.session_dialogs_1_file({}, { locale })
      : m.session_dialogs_files_changed_files(
          { files_changed: checkpoint.filesChanged },
          { locale }
        );
  return (
    <>
      <Pill className="tabular-nums" size="xs" tone="neutral">
        {fileCountLabel}
      </Pill>
      <span className="hidden items-center gap-1 font-mono text-transcript-caption tabular-nums sm:inline-flex">
        {checkpoint.insertions > 0 ? (
          <span className="font-medium text-success">+{checkpoint.insertions}</span>
        ) : null}
        {checkpoint.deletions > 0 ? (
          <span className="font-medium text-destructive">−{checkpoint.deletions}</span>
        ) : null}
      </span>
    </>
  );
}
