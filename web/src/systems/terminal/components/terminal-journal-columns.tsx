import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { cn, Table, TableBody, TableHead, TableHeader, TableRow } from "@compozy/ui";

/** Keep every column in DOM order. In a narrow pane, each command gets its own
 * line between the actor and the outcome. The loading rows share this layout. */
export function TerminalJournalTableFrame({
  children,
  compact,
  loading = false,
}: {
  children: ReactNode;
  compact?: boolean;
  loading?: boolean;
}) {
  const locale = useLocale();

  return (
    <div className="@container/journal min-h-0 min-w-0 flex-1 overflow-y-auto">
      <Table
        aria-label={loading ? undefined : m.terminal_command_journal({}, { locale })}
        aria-hidden={loading || undefined}
        className="table-fixed @max-[54rem]/journal:block"
        overflowX="hidden"
      >
        <TerminalJournalColumns compact={compact} />
        <TableBody
          className={cn(
            "@max-[54rem]/journal:block",
            "@max-[54rem]/journal:[&_tr]:flex @max-[54rem]/journal:[&_tr]:flex-wrap @max-[54rem]/journal:[&_tr]:items-center",
            "@max-[54rem]/journal:[&_tr]:gap-x-3 @max-[54rem]/journal:[&_tr]:gap-y-1.5 @max-[54rem]/journal:[&_tr]:px-3 @max-[54rem]/journal:[&_tr]:py-2.5",
            "@max-[54rem]/journal:[&_td]:h-auto @max-[54rem]/journal:[&_td]:min-w-0 @max-[54rem]/journal:[&_td]:p-0",
            "@max-[54rem]/journal:[&_td:nth-child(2)]:flex-1 @max-[54rem]/journal:[&_td:nth-child(3)]:basis-full @max-[54rem]/journal:[&_td:nth-child(7)]:ms-auto"
          )}
        >
          {children}
        </TableBody>
      </Table>
    </div>
  );
}

/**
 * The journal's column heads, shared by the live table and its loading shape. `compact` folds the
 * attribute columns away while the record rail is open.
 */
export function TerminalJournalColumns({ compact = false }: { compact?: boolean }) {
  const locale = useLocale();

  return (
    <TableHeader className="@max-[54rem]/journal:sr-only">
      <TableRow>
        <TableHead className="w-18">{m.terminal_when({}, { locale })}</TableHead>
        <TableHead className="w-35">{m.terminal_who({}, { locale })}</TableHead>
        <TableHead>{m.terminal_command({}, { locale })}</TableHead>
        <TableHead className="w-43">{m.terminal_result({}, { locale })}</TableHead>
        {compact ? null : (
          <>
            <TableHead className="w-30">{m.terminal_permission({}, { locale })}</TableHead>
            <TableHead className="w-29">{m.terminal_confidence({}, { locale })}</TableHead>
            <TableHead aria-label={m.terminal_recording({}, { locale })} className="w-13" />
          </>
        )}
      </TableRow>
    </TableHeader>
  );
}
