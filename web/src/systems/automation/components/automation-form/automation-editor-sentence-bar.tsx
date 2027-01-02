import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Check, TriangleAlert } from "@compozy/ui/icons";

import { EntityDialogToolbar, Pill } from "@compozy/ui";

import type { AutomationSentence } from "../../lib/automation-sentence";
import { AutomationSentenceText } from "../automation-row-parts";

interface AutomationEditorSentenceBarProps {
  sentence: AutomationSentence;
  ready: boolean;
  /** The automation can be saved, but its action waits for permission. */
  onlyReports?: boolean;
}

function EditorStatus({ ready, onlyReports }: { ready: boolean; onlyReports: boolean }) {
  const locale = useLocale();
  if (ready && onlyReports) {
    return (
      <Pill data-testid="automation-editor-status" tone="neutral">
        {m.automation_only_reports({}, { locale })}
      </Pill>
    );
  }
  return (
    <Pill data-testid="automation-editor-status" tone={ready ? "success" : "warning"}>
      {ready ? <Check aria-hidden="true" /> : <TriangleAlert aria-hidden="true" />}
      {ready ? m.automation_ready({}, { locale }) : m.automation_needs_a_fix({}, { locale })}
    </Pill>
  );
}

/**
 * The live sentence under the editor head: `describeAutomation(draft)` with
 * missing parts dashed, and the status pill "Ready", "Only reports" or "Needs a fix". On a
 * phone the pill goes below the sentence, so the sentence keeps the full width.
 */
export function AutomationEditorSentenceBar({
  sentence,
  ready,
  onlyReports = false,
}: AutomationEditorSentenceBarProps) {
  return (
    <EntityDialogToolbar
      className="border-b border-line-soft bg-sunken"
      data-testid="automation-editor-sentence-bar"
      leading={
        <p
          aria-live="polite"
          className="min-w-0 grow-999 basis-60 wrap-anywhere text-small-body leading-snug text-muted-foreground"
          data-testid="automation-editor-sentence"
        >
          <AutomationSentenceText sentence={sentence} />
        </p>
      }
      trailing={<EditorStatus onlyReports={onlyReports} ready={ready} />}
    />
  );
}
