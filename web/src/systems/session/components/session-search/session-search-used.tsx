import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { Icon, Time } from "@compozy/ui";
import { FileText, SquareTerminal } from "@compozy/ui/icons";

import type { SessionSearchUsed } from "../../lib/session-search-row";
import { sessionSearchUses } from "../../lib/session-search-uses";
import { SearchSegments } from "./search-segments";

function UsedIcon({ kind, className }: Pick<SessionSearchUsed, "kind"> & { className?: string }) {
  return <Icon as={kind === "file" ? FileText : SquareTerminal} className={className} size="sm" />;
}

/** The file or the command in the row of its session. */
export function SessionSearchUsedLine({ used }: { used: SessionSearchUsed }) {
  return (
    <span className="flex min-w-0 items-center gap-2 text-fg-2">
      <UsedIcon className="shrink-0 text-subtle" kind={used.kind} />
      <span className="min-w-0 truncate font-mono text-eyebrow leading-5">
        <SearchSegments segments={used.segments} />
      </span>
    </span>
  );
}

/** The file or the command above the messages of its session. */
export function SessionSearchUsedCard({ used, at }: { used: SessionSearchUsed; at?: string }) {
  const locale = useLocale();
  const uses = sessionSearchUses(used, locale);
  return (
    <div
      className="flex items-start gap-3 rounded-lg border border-line px-4 py-3"
      data-slot="session-search-used"
    >
      <UsedIcon className="mt-0.5 shrink-0 text-subtle" kind={used.kind} />
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="font-mono text-small-body leading-5 break-all text-fg">
          <SearchSegments segments={used.segments} />
        </span>
        <span className="text-small-body text-subtle">
          {at ? (
            <>
              {m.session_list_search_last_use({ uses }, { locale })} <Time iso={at} />
            </>
          ) : (
            uses
          )}
        </span>
      </div>
    </div>
  );
}
