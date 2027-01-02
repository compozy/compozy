/** The items of a day card: new first, then pending, then the finished ones under a fold. */
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Disclosure, Pill, cn } from "@compozy/ui";
import { Check, TriangleAlert } from "@compozy/ui/icons";

import { isSingular } from "@/lib/plural";

import { briefingText, type DayItem, type DaySection } from "../../lib/day-card";
import { webLink } from "../../lib/session-report";

function ItemText({ item }: { item: DayItem }) {
  const url = webLink(item.resource_ref);
  if (!url) return item.title;
  return (
    <a
      className="rounded-xs underline decoration-line-strong underline-offset-2 hover:decoration-current focus-visible:shadow-focus-ring focus-visible:outline-none"
      href={url}
      rel="noreferrer"
      target="_blank"
    >
      {item.title}
    </a>
  );
}

function OpenItem({ item, fresh = false }: { item: DayItem; fresh?: boolean }) {
  const locale = useLocale();
  return (
    <li className="flex gap-2.5">
      <span aria-hidden="true" className="flex h-lh w-3 shrink-0 items-center justify-center">
        <span className="size-1.5 rounded-full bg-line-strong" />
      </span>
      <span
        className={cn(
          "min-w-0 flex-1 text-pretty wrap-anywhere",
          fresh ? "font-medium text-fg-strong" : "text-fg"
        )}
      >
        <ItemText item={item} />{" "}
        {fresh ? (
          <Pill className="ms-0.5 align-middle" size="xs" tone="brand">
            {m.session_background_day_new({}, { locale })}
          </Pill>
        ) : null}
      </span>
    </li>
  );
}

function DoneItems({ items }: { items: readonly DayItem[] }) {
  const locale = useLocale();
  if (items.length === 0) return null;
  const count = items.length;
  return (
    <Disclosure
      label={
        isSingular(count, locale)
          ? m.session_background_day_done_one({ count }, { locale })
          : m.session_background_day_done_other({ count }, { locale })
      }
    >
      <ul className="flex flex-col gap-1.5">
        {items.map(item => (
          <li className="flex gap-2.5 text-muted-foreground" key={item.key}>
            <span aria-hidden="true" className="flex h-lh w-3 shrink-0 items-center justify-center">
              <Check className="size-3 text-subtle" />
            </span>
            <span className="min-w-0 flex-1 text-pretty wrap-anywhere">
              <ItemText item={item} />
            </span>
          </li>
        ))}
      </ul>
    </Disclosure>
  );
}

function Incomplete({ empty }: { empty: boolean }) {
  const locale = useLocale();
  return (
    <p className="flex gap-2 text-small-body text-pretty text-fg-2">
      <TriangleAlert aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-warning" />
      {empty
        ? m.session_background_day_incomplete_empty({}, { locale })
        : m.session_background_day_incomplete({}, { locale })}
    </p>
  );
}

function SectionItems({ section }: { section: DaySection }) {
  const { fresh, open, done, body, incomplete } = section;
  const listed = fresh.length + open.length + done.length > 0;
  const words = listed ? "" : briefingText(body);
  return (
    <>
      {incomplete ? <Incomplete empty={!listed && !words} /> : null}
      {words ? (
        <p className="text-pretty wrap-anywhere whitespace-pre-line text-fg-2">{words}</p>
      ) : null}
      {fresh.length + open.length > 0 ? (
        <ul className="flex flex-col gap-2.5">
          {fresh.map(item => (
            <OpenItem fresh item={item} key={item.key} />
          ))}
          {open.map(item => (
            <OpenItem item={item} key={item.key} />
          ))}
        </ul>
      ) : null}
      <DoneItems items={done} />
    </>
  );
}

export function DayNewCount({ count, size }: { count: number; size: "xs" | "sm" }) {
  const locale = useLocale();
  if (count === 0) return null;
  return (
    <Pill size={size} tone="brand">
      {isSingular(count, locale)
        ? m.session_background_day_new_one({ count }, { locale })
        : m.session_background_day_new_other({ count }, { locale })}
    </Pill>
  );
}

export function DayCardSections({
  sections,
  className,
}: {
  sections: readonly DaySection[];
  className?: string;
}) {
  return (
    <div className={cn("flex flex-col gap-4", className)}>
      {sections.map(section => (
        <section aria-label={section.title} className="flex flex-col gap-2.5" key={section.id}>
          <h4 className="text-meta font-medium wrap-anywhere text-muted-foreground">
            {section.title}
          </h4>
          <SectionItems section={section} />
        </section>
      ))}
    </div>
  );
}
