/** The items of a day card: new first, then pending, then the finished ones under a fold. */
import { Check } from "@compozy/ui/icons";

import { Disclosure, Pill, cn } from "@compozy/ui";

import { COMPANION_COPY } from "./companion-copy";
import type { DayGroup, DayItem } from "./day";
import { useDraftCopy } from "./hooks/use-draft-copy";

function Row({ item, fresh = false }: { item: DayItem; fresh?: boolean }) {
  const t = useDraftCopy(COMPANION_COPY);
  return (
    <li className="flex gap-2.5">
      <span aria-hidden="true" className="flex h-lh w-3 shrink-0 items-center justify-center">
        <span className="size-1.5 rounded-full bg-line-strong" />
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className={cn("text-pretty", fresh ? "font-medium text-fg-strong" : "text-fg")}>
          {item.text}
          {fresh ? (
            <Pill className="ms-1.5 align-middle" size="xs" tone="brand">
              {t.new}
            </Pill>
          ) : null}
        </span>
        {item.note ? <span className="text-meta text-muted-foreground">{item.note}</span> : null}
      </div>
    </li>
  );
}

function Finished({ items }: { items: readonly DayItem[] }) {
  const t = useDraftCopy(COMPANION_COPY);
  if (items.length === 0) return null;
  return (
    <Disclosure label={t.done(items.length)}>
      <ul className="flex flex-col gap-1.5">
        {items.map(item => (
          <li className="flex gap-2.5 text-muted-foreground" key={item.id}>
            <span className="flex h-lh w-3 shrink-0 items-center justify-center">
              <Check aria-hidden="true" className="size-3 text-subtle" />
            </span>
            <span className="min-w-0 flex-1 text-pretty">{item.text}</span>
          </li>
        ))}
      </ul>
    </Disclosure>
  );
}

/** A schedule with something new leads the card. */
function newestFirst(groups: readonly DayGroup[]) {
  return [...groups].sort((a, b) => Number(b.fresh.length > 0) - Number(a.fresh.length > 0));
}

export function DayGroups({
  groups,
  className,
}: {
  groups: readonly DayGroup[];
  className?: string;
}) {
  return (
    <div className={cn("flex flex-col gap-4", className)}>
      {newestFirst(groups).map(group => (
        <section aria-label={group.schedule} className="flex flex-col gap-2.5" key={group.id}>
          <div className="flex items-baseline justify-between gap-3 text-meta">
            <h4 className="font-medium text-muted-foreground">{group.schedule}</h4>
            <span className="text-subtle tabular-nums">{group.ranAt}</span>
          </div>
          <ul className="flex flex-col gap-2.5">
            {group.fresh.map(item => (
              <Row fresh item={item} key={item.id} />
            ))}
            {group.pending.map(item => (
              <Row item={item} key={item.id} />
            ))}
          </ul>
          <Finished items={group.done} />
        </section>
      ))}
    </div>
  );
}
