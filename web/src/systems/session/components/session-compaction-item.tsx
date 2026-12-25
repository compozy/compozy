import type { SessionCompactionItemData } from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, Ban, CircleDashed, FoldVertical } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Disclosure, Marker, type MarkerTone, Spinner } from "@compozy/ui";

import { useDisclosureChoice } from "../hooks/use-disclosure-choice";
import { MessageMarkdown } from "./message-markdown";

export interface SessionCompactionItemProps {
  item: SessionCompactionItemData;
}

interface CompactionView {
  tone: MarkerTone;
  icon: ReactNode;
  label: string;
  /** The subject reads at the marker's `<b>` ink; muted states stay one step quieter. */
  emphasized: boolean;
}

// The agent's own status, never CompozyOS's: only `in_progress` is live and only
// the three terminal words have a sentence of their own. Anything else is a
// vendor status (for example `…_paused`) passed through verbatim — not finished,
// so it never borrows a terminal sentence or tone.
function compactionView(status: string, locale: Locale): CompactionView {
  switch (status) {
    case "in_progress":
      return {
        tone: "neutral",
        icon: (
          <Spinner
            aria-hidden="true"
            data-testid="session-compaction-spinner"
            className="size-3 text-subtle"
          />
        ),
        label: m.session_inspector_compacting_context({}, { locale }),
        emphasized: true,
      };
    case "completed":
      return {
        tone: "neutral",
        icon: <FoldVertical />,
        label: m.session_inspector_context_compacted({}, { locale }),
        emphasized: true,
      };
    case "failed":
      return {
        tone: "destructive",
        icon: <AlertCircle />,
        label: m.session_inspector_context_compaction_failed({}, { locale }),
        emphasized: true,
      };
    case "cancelled":
      return {
        tone: "neutral",
        icon: <Ban />,
        label: m.session_inspector_context_compaction_cancelled({}, { locale }),
        emphasized: false,
      };
    default:
      return { tone: "neutral", icon: <CircleDashed />, label: status, emphasized: false };
  }
}

/**
 * One observed agent compaction as a calm timeline row: a tone glyph plus one
 * sentence (`Marker`), with the agent's summary — when it sent one — behind a
 * closed "Summary" disclosure. The same compaction id updates in place, so the
 * row follows the item from "Compacting context…" to its terminal state.
 */
export function SessionCompactionItem({ item }: SessionCompactionItemProps) {
  const locale = useLocale();
  const [summaryOpen, setSummaryOpen] = useDisclosureChoice(`compaction:${item.compaction_id}`);

  const view = compactionView(item.status, locale);
  const failed = item.status === "failed";
  const summary = item.summary?.trim() ? item.summary : null;
  const error = failed && item.error?.trim() ? item.error : null;
  const label = view.emphasized ? <b>{view.label}</b> : view.label;

  return (
    <div
      data-testid="session-compaction-item"
      data-status={item.status}
      className="flex min-w-0 flex-col"
    >
      <Marker role={failed ? "alert" : "status"} tone={view.tone} icon={view.icon}>
        {label}
        {error ? (
          <>
            {" — "}
            <span data-testid="session-compaction-error" className="wrap-anywhere">
              {error}
            </span>
          </>
        ) : null}
      </Marker>
      {summary ? (
        <Disclosure
          label={m.session_inspector_summary({}, { locale })}
          open={summaryOpen === true}
          onOpenChange={setSummaryOpen}
          size="md"
          className="ml-1"
          contentProps={{ className: "pt-0.5" }}
          data-testid="session-compaction-summary"
        >
          <div
            aria-label={m.session_inspector_compaction_summary({}, { locale })}
            data-testid="session-compaction-summary-content"
            role="region"
            tabIndex={0}
            className="mb-1 ml-transcript-detail-indent max-h-60 overflow-y-auto border-l border-line pl-transcript-detail-gutter text-transcript-body leading-relaxed text-muted-foreground select-text focus-visible:shadow-focus-ring focus-visible:outline-none"
          >
            <MessageMarkdown content={summary} compact="relaxed" openPaths />
          </div>
        </Disclosure>
      ) : null}
    </div>
  );
}
