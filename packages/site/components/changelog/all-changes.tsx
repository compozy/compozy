"use client";
import * as m from "@compozy/i18n/messages/site_changelog";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** "Every merged change": the full record of a release, folded until asked for. */
import { Button, cn } from "@compozy/ui";
import { ChevronDown } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { HAIRLINE } from "@/components/site/layout";

const ALL_CHANGES_PANEL_ID = "all-changes-panel";

export function AllChanges({
  total,
  startOpen,
  children,
}: {
  total: number;
  startOpen: boolean;
  children: ReactNode;
}) {
  const locale = useSiteLocale();
  const [open, setOpen] = useState(startOpen);
  return (
    <section id="all-changes" className={cn("mt-14 scroll-mt-6 border-t pt-10", HAIRLINE)}>
      <Button
        variant="outline"
        aria-expanded={open}
        aria-controls={ALL_CHANGES_PANEL_ID}
        onClick={() => setOpen(value => !value)}
      >
        {m.site_changelog_all({}, { locale })} {total.toLocaleString(locale)}
        <ChevronDown aria-hidden className={cn("transition-transform", open && "rotate-180")} />
      </Button>
      <div
        id={ALL_CHANGES_PANEL_ID}
        hidden={!open}
        className={cn("mt-8 flex flex-col gap-9", !open && "hidden")}
      >
        {children}
      </div>
    </section>
  );
}
