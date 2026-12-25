import type { AlignedDiffLine } from "@compozy/client-core";
import * as tools from "@compozy/i18n/messages/transcript_tools";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { CopyIconButton, ToolCallRow, DiffCard, type DiffCardLine } from "@compozy/ui";
import { ChevronsUpDown } from "@compozy/ui/icons";

import { useDisclosureChoice } from "../../hooks/use-disclosure-choice";

/** Lines a collapsed diff shows before "Show full diff". */
const COLLAPSED_LINES = 12;
/** Unchanged lines a collapsed diff keeps above its first change. */
const LEADING_CONTEXT = 3;

/** The collapsed window: it opens just above the first change so the change shows. */
function collapsedWindow(lines: readonly AlignedDiffLine[]): readonly AlignedDiffLine[] {
  const firstChange = lines.findIndex(line => line.kind !== "context");
  const start = Math.min(
    Math.max(0, firstChange - LEADING_CONTEXT),
    Math.max(0, lines.length - COLLAPSED_LINES)
  );
  return lines.slice(start, start + COLLAPSED_LINES);
}

function lineId(line: AlignedDiffLine): string {
  return `${line.kind}:${line.oldIndex ?? ""}:${line.newIndex ?? ""}`;
}

/**
 * A file change as a diff card: path and colored `+a −d` header, the aligned
 * lines collapsed to a dozen around the first change with a control that opens
 * the rest.
 */
export function ToolDiffBody({
  path,
  lines,
  testId,
}: {
  path?: string;
  lines: readonly AlignedDiffLine[];
  testId: string;
}) {
  const locale = useLocale();

  const [showFull, setShowFull] = useDisclosureChoice("diff");
  const visible = showFull ? lines : collapsedWindow(lines);
  const hidden = lines.length - visible.length;
  const cardLines: DiffCardLine[] = visible.map(line => ({
    id: lineId(line),
    kind: line.kind,
    text: line.text,
  }));
  return (
    <>
      <div className="flex items-center gap-2">
        <ToolCallRow.Badge>{tools.transcript_tools_file_only({}, { locale })}</ToolCallRow.Badge>
        <span className="text-transcript-meta">
          {(lines.length === 1
            ? tools.transcript_tools_line_count_one
            : tools.transcript_tools_line_count_many)(
            { count: lines.length.toLocaleString(locale) },
            { locale }
          )}
        </span>
        <CopyIconButton
          value={lines
            .map(line => (line.kind === "add" ? "+" : line.kind === "del" ? "-" : " ") + line.text)
            .join("\n")}
          copyLabel={tools.transcript_tools_copy_diff({}, { locale })}
        />
      </div>
      <DiffCard
        data-testid={testId}
        {...(path ? { path: <span title={path}>{path}</span> } : {})}
        additions={lines.filter(line => line.kind === "add").length}
        deletions={lines.filter(line => line.kind === "del").length}
        lines={cardLines}
        footer={
          hidden > 0 ? (
            <button
              type="button"
              onClick={() => setShowFull(true)}
              className="flex min-h-6 w-fit max-w-full items-center gap-1 rounded-xs px-1 text-left text-transcript-meta text-subtle transition-colors duration-base hover:bg-hover hover:text-fg focus-visible:shadow-focus-inset focus-visible:outline-none motion-reduce:transition-none"
            >
              <ChevronsUpDown aria-hidden="true" className="size-3 shrink-0" />
              {m.transcript_cards_show_full_diff({}, { locale })}
              {lines.length} {m.transcript_cards_lines_2({}, { locale })}
            </button>
          ) : undefined
        }
      />
    </>
  );
}
