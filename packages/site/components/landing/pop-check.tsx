"use client";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";
import * as messages from "@compozy/i18n/messages/site_landing";

/**
 * The comparison's check mark. The HTML serves it in place; a table still below the fold at
 * hydration pops its checks in row by row when it arrives.
 */
import { Check } from "@compozy/ui/icons";
import { m } from "motion/react";

import { useArrival } from "@/components/site/hooks/use-arrival";

export function PopCheck({ index }: { index: number }) {
  const locale = useSiteLocale();
  const yes = messages.site_landing_yes({}, { locale });
  const { ref, progress } = useArrival<HTMLSpanElement>({
    delay: 0.1 * index,
    type: "spring",
    stiffness: 320,
    damping: 14,
  });
  return (
    <m.span ref={ref} aria-label={yes} className="inline-block" style={{ scale: progress }}>
      <Check aria-hidden className="size-5 text-white" />
      <span className="sr-only">{yes}</span>
    </m.span>
  );
}
