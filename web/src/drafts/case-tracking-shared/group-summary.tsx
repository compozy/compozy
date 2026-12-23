/** One line for a collapsed group: how many attempts it holds and every outcome, worst first. */
import { outcomeCount, plural } from "./labels";
import { OutcomeMark } from "./marks";
import { outcomesOf, type GroupRow } from "./selectors";

export function GroupSummary({ rows }: { rows: readonly GroupRow[] }) {
  return (
    <span className="inline-flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
      <span>{plural(rows.length, "other attempt", "other attempts")}</span>
      {outcomesOf(rows).map(({ status, count }) => (
        <span className="inline-flex items-center gap-1.5 text-muted-foreground" key={status}>
          <OutcomeMark className="size-3" status={status} />
          {outcomeCount(status, count)}
        </span>
      ))}
    </span>
  );
}
