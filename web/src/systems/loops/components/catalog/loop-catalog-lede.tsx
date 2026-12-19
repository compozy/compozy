import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { LoopPageLede, LoopPageLedeSkeleton } from "../loop-page-lede";

const catalogLedeForLocale = (locale = getLocale()) =>
  m.loops_repeatable_jobs_that_keep_working_on_a_goal({}, { locale });

interface LoopCatalogLedeProps {
  /** Server-owned total for the active filter set, not the loaded-page length. */
  total: number;
  workspaceLabel?: string;
}

/**
 * Catalog lede on the shared `LoopPageLede` anatomy (name, meta, lede, `.dh` hairline).
 *
 * The count is the server total the catalog page reports, so it stays honest while
 * more pages load. Nothing here is derived from the rows on screen.
 */
export function LoopCatalogLede({ total, workspaceLabel }: LoopCatalogLedeProps) {
  const locale = useLocale();

  const count = `${total} ${total === 1 ? m.loops_loop_2({}, { locale }) : m.loops_loops_2({}, { locale })}`;
  return (
    <LoopPageLede
      lede={catalogLedeForLocale(locale)}
      meta={[count, ...(workspaceLabel ? [workspaceLabel] : [])]}
      name="Loops"
      tags={[]}
      testId="loop-catalog-lede"
    />
  );
}

/** The catalog lede before the first read: heading and sentence are static, the count is not. */
export function LoopCatalogLedeSkeleton({
  workspaceLabel,
}: Pick<LoopCatalogLedeProps, "workspaceLabel">) {
  const locale = useLocale();

  return (
    <LoopPageLedeSkeleton
      lede={catalogLedeForLocale(locale)}
      meta={workspaceLabel ? 2 : 1}
      name="Loops"
      testId="loop-catalog-lede"
    />
  );
}
