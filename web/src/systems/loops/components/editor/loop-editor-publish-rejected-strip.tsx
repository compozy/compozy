import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";

import { withOccurrenceKeys } from "@/lib/occurrence-keys";

import type { LoopValidationIssue } from "../../types";

interface LoopEditorPublishRejectedStripProps {
  message: string;
  issues: readonly LoopValidationIssue[];
  /** The version the editor still holds — a rejected publish never advances it. */
  version: number | undefined;
  /** When true the dock's lint is stale, so the strip is the sole issue carrier. */
  dockStale?: boolean;
  /** A 422 validation rejection shows the kept-version meta; transport failures do not. */
  failureKind?: "rejected" | "transport" | null;
}

/**
 * The publish-rejected strip (`loop-editor-states.html` → `state-publish-rejected`): a danger
 * notice between the canvas and the validation dock, carrying the daemon's own issue list so
 * the fix path is visible without expanding the dock, and stating plainly that the compare-and
 * swap version was kept. Nothing was saved — the version pill is unchanged.
 */
export function LoopEditorPublishRejectedStrip({
  message,
  issues,
  version,
  dockStale = false,
  failureKind = null,
}: LoopEditorPublishRejectedStripProps) {
  const locale = useLocale();

  return (
    <div
      className="flex max-h-48 flex-none flex-col gap-1.5 overflow-y-auto wrap-anywhere border-t border-destructive/40 bg-destructive-tint px-3.5 py-2"
      data-testid="loop-editor-publish-error"
      role="alert"
    >
      <p className="flex items-center gap-2 text-form-label text-destructive">
        <AlertCircle aria-hidden="true" className="size-3.5 shrink-0" />
        {message}
        {failureKind === "rejected" ? (
          <span className="ms-auto font-mono text-mono-id text-subtle">
            422 · expected_version v{version ?? "?"} {m.loops_kept({}, { locale })}
          </span>
        ) : null}
      </p>
      {dockStale && issues.length > 0 ? (
        <ul className="flex flex-col gap-0.5 ps-5.5" data-testid="loop-editor-publish-error-issues">
          {withOccurrenceKeys(
            issues,
            issue =>
              `${issue.node_id ?? ""}\u0000${issue.code}\u0000${issue.severity}\u0000${issue.message}`
          ).map(({ item: issue, key }) => (
            <li
              className="text-form-hint leading-snug text-fg"
              data-testid="loop-editor-publish-error-issue"
              key={key}
            >
              <span className="font-mono text-mono-id font-medium text-fg-strong">
                {issue.node_id || m.loops_graph_2({}, { locale })}
              </span>{" "}
              · {issue.message}{" "}
              <span className="font-mono text-mono-id text-subtle">
                {m.loops_code_2({}, { locale })} {issue.code}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}
