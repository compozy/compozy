import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { Download, Maximize2, Scissors } from "@compozy/ui/icons";
import type { ComponentProps } from "react";

import { Button } from "@compozy/ui";

import { cn } from "@/lib/utils";
import { useDisclosureChoice } from "../../hooks/use-disclosure-choice";
import {
  formatPayloadSize,
  PAYLOAD_EXPANDED_MAX_CHARS,
  PAYLOAD_PREVIEW_MAX_LINES,
  payloadTruncationNote,
  truncatePayload,
  type PayloadTruncation,
} from "../../lib/session-payload-truncation";
import { DetailPre } from "./detail-pre";

export interface DetailPayloadProps extends Omit<ComponentProps<"pre">, "children"> {
  /** The whole payload; the model decides how much of it renders. */
  text: string;
  /** File name for Download; the payload downloads as plain text. */
  downloadName?: string;
  maxLines?: number;
  /** Start with the whole payload shown (a find landing on text past the preview). */
  defaultExpanded?: boolean;
}

function downloadText(text: string, name: string): void {
  if (typeof document === "undefined" || typeof URL.createObjectURL !== "function") return;
  const url = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  link.click();
  URL.revokeObjectURL(url);
}

/** How much of the payload is on screen, in the unit that cut the preview. */
function PayloadNote({
  model,
  previewedBy,
}: {
  model: PayloadTruncation;
  previewedBy: PayloadTruncation["truncatedBy"];
}) {
  const locale = useLocale();
  // A size already names both sizes: nothing follows it.
  if (model.truncatedBy === "size") return payloadTruncationNote(model, locale);
  const size = formatPayloadSize(model.bytes, locale);
  if (previewedBy === "size") return m.transcript_cards_all_size({ size }, { locale });
  return (
    <>
      {model.truncated
        ? payloadTruncationNote(model, locale)
        : m.transcript_cards_all_value_lines(
            { value: model.totalLines.toLocaleString(locale) },
            { locale }
          )}
      <span aria-hidden="true" className="px-1.5 text-faint">
        ·
      </span>
      {size}
    </>
  );
}

/**
 * A tool payload inside the detail rail, bounded (US-019.EC-2). Past the
 * preview the strip says how much is shown of how much — "Showing the first
 * 200 of 12,480 lines · 1.8 MB", or "Showing the first 64 KB of 5.0 MB" for long
 * lines — and offers Show all (the rest renders in the same scrolling body) and
 * Download (the payload as a file). A payload that would freeze the window stops
 * at the expanded limit, and Download has the rest. Within the bound the strip
 * never appears.
 */
export function DetailPayload({
  text,
  downloadName = "tool-output.txt",
  maxLines = PAYLOAD_PREVIEW_MAX_LINES,
  defaultExpanded = false,
  className,
  ...props
}: DetailPayloadProps) {
  const locale = useLocale();

  // A payload that starts whole does so for a match: a choice from an earlier look does not hide it.
  const [choice, choose] = useDisclosureChoice(defaultExpanded ? null : `payload:${downloadName}`);
  const expanded = choice ?? defaultExpanded;
  const preview = truncatePayload(text, { maxLines });
  const model = expanded ? truncatePayload(text, { maxLines, expanded }) : preview;
  return (
    <div className="flex min-h-0 min-w-0 flex-col gap-1" data-testid="detail-payload">
      {/* The row body bounds the whole payload at 256px (`tool-call-row-body`, a
          flex column): the output is the one child allowed to shrink, so it scrolls
          inside whatever height is left and the strip below it — counts, Show all,
          Download — stays in view instead of being clipped past the body's edge
          (task_07 VC-08). Show all renders every line in the same box. */}
      <DetailPre {...props} className={cn("min-h-0 shrink", className)}>
        {model.text}
      </DetailPre>
      {preview.truncated ? (
        <div
          className="flex min-w-0 shrink-0 flex-wrap items-center gap-1.5 px-0.5 text-transcript-caption text-subtle"
          data-testid="detail-payload-truncation"
          data-expanded={expanded}
        >
          <Scissors aria-hidden="true" className="size-3 shrink-0 text-faint" />
          <span
            className="min-w-0 flex-[1_1_12rem] wrap-anywhere tabular-nums"
            data-testid="detail-payload-note"
          >
            <PayloadNote model={model} previewedBy={preview.truncatedBy} />
          </span>

          <Button
            data-testid="detail-payload-show-all"
            aria-expanded={expanded}
            onClick={() => choose(!expanded)}
            size="xs"
            type="button"
            variant="ghost"
          >
            <Maximize2 aria-hidden="true" className="size-3" />
            {expanded
              ? m.transcript_cards_show_less({}, { locale })
              : text.length > PAYLOAD_EXPANDED_MAX_CHARS
                ? m.transcript_cards_show_more({}, { locale })
                : m.transcript_cards_show_all({}, { locale })}
          </Button>
          <Button
            data-testid="detail-payload-download"
            onClick={() => downloadText(text, downloadName)}
            size="xs"
            type="button"
            variant="ghost"
          >
            <Download aria-hidden="true" className="size-3" />
            {m.transcript_cards_download({}, { locale })}
          </Button>
        </div>
      ) : null}
    </div>
  );
}
