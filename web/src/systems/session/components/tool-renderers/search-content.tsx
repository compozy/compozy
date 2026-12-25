import * as tools from "@compozy/i18n/messages/transcript_tools";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { searchToolView, shortenSearchPath } from "../../lib/tool-search-view";
import type { UIMessage } from "../../types";

const VISIBLE_RESULT_LINES = 20;

/** The first result lines as bare mono paths, with a count of the rest. */
function SearchMatchLines({ lines }: { lines: string[] }) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-col gap-px font-mono text-transcript-caption text-subtle">
      {lines.slice(0, VISIBLE_RESULT_LINES).map(line => (
        <span key={line} className="truncate" title={line}>
          {shortenSearchPath(line)}
        </span>
      ))}
      {lines.length > VISIBLE_RESULT_LINES ? (
        <span className="text-muted-foreground">
          +{lines.length - VISIBLE_RESULT_LINES} {m.transcript_cards_more({}, { locale })}
        </span>
      ) : null}
    </div>
  );
}

/**
 * Search detail as bare mono lines in the rail — the pattern as a context line,
 * matches as plain subtle text. No bordered list, no per-line icons.
 */
export function SearchContent({ message }: { message: UIMessage }) {
  const locale = useLocale();

  const { pattern, scope, lines, hasResult } = searchToolView(message);

  return (
    <div className="flex min-w-0 flex-col gap-1" data-testid="search-content">
      {pattern ? (
        <div className="wrap-anywhere font-mono text-transcript-caption text-subtle">
          {pattern}
          {scope ? (
            <span className="ms-1.5 text-muted-foreground">
              {m.transcript_cards_in({}, { locale })} {scope}
            </span>
          ) : null}
        </div>
      ) : null}
      {hasResult && lines.length > 0 ? (
        <span className="text-transcript-meta text-subtle">
          {(message.toolName === "Glob"
            ? lines.length === 1
              ? tools.transcript_tools_file_count_one
              : tools.transcript_tools_file_count_many
            : lines.length === 1
              ? tools.transcript_tools_match_count_one
              : tools.transcript_tools_match_count_many)(
            { count: lines.length.toLocaleString(locale) },
            { locale }
          )}
        </span>
      ) : null}
      {lines.length > 0 ? (
        <SearchMatchLines lines={lines} />
      ) : hasResult ? (
        <span className="text-transcript-caption text-muted-foreground italic">
          {m.transcript_cards_no_matches({}, { locale })}
        </span>
      ) : null}
    </div>
  );
}
