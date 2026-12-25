import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Fragment, type ReactNode } from "react";

import { ListingRow, Time } from "@compozy/ui";

import { loopFactsSegments, loopLastRunFact } from "../../lib/loop-catalog-presentation";
import type { LoopCatalogEntry } from "../../types";

interface LoopCatalogFactsProps {
  entry: LoopCatalogEntry;
  /** Rows use the listing meta dot; cards join with a middot. */
  separator: "dot" | "middot";
}

/**
 * One facts list for both catalog views, in sans. The last run reads as plain
 * recency; its id lives on the run page.
 */
export function LoopCatalogFacts({ entry, separator }: LoopCatalogFactsProps) {
  const locale = useLocale();

  const texts = loopFactsSegments(entry, locale);
  const lastRun = loopLastRunFact(entry);
  const nodes: { key: string; node: ReactNode }[] = texts.map(text => ({
    key: text,
    node: <span>{text}</span>,
  }));
  if (lastRun) {
    nodes.push({
      key: lastRun.id,
      node: (
        <span className="inline-flex items-center gap-1" title={lastRun.id}>
          {m.loops_last_run({}, { locale })} <Time iso={lastRun.iso} />
        </span>
      ),
    });
  }
  return (
    <>
      {nodes.map((item, index) => (
        <Fragment key={item.key}>
          {index > 0 ? (
            separator === "dot" ? (
              <ListingRow.MetaDot />
            ) : (
              <span aria-hidden="true"> · </span>
            )
          ) : null}
          {item.node}
        </Fragment>
      ))}
    </>
  );
}
