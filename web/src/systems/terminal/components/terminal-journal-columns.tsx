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
  return (
    <div className="@container/journal min-h-0 min-w-0 flex-1 overflow-y-auto">
      <Table
        aria-label={loading ? undefined : "Command journal"}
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
  return (
    <TableHeader className="@max-[54rem]/journal:sr-only">
      <TableRow>
        <TableHead className="w-18">When</TableHead>
        <TableHead className="w-35">Who</TableHead>
        <TableHead>Command</TableHead>
        <TableHead className="w-43">Result</TableHead>
        {compact ? null : (
          <>
            <TableHead className="w-30">Permission</TableHead>
            <TableHead className="w-29">Confidence</TableHead>
            <TableHead aria-label="Recording" className="w-13" />
          </>
        )}
      </TableRow>
    </TableHeader>
  );
}
