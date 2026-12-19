"use client";
import * as m from "@compozy/i18n/messages/site_error";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

import { SiteShell } from "@/components/site/site-shell";
import { CONTAINER } from "@/components/site/layout";
import { H1, Lead, PrimaryCta, SecondaryCta, Small } from "@/components/site/primitives";
import { cn } from "@compozy/ui";

export default function NotFound() {
  const locale = useSiteLocale();
  return (
    <SiteShell>
      <section
        className={cn(CONTAINER, "flex flex-1 flex-col justify-center pt-40 pb-32 md:pt-48")}
      >
        <Small className="font-mono text-brand-strong">404</Small>
        <div className="mt-5 max-w-[760px]">
          <H1>{m.site_error_missing({}, { locale })}</H1>
          <Lead className="max-w-[560px]">{m.site_error_moved({}, { locale })}</Lead>
        </div>
        <div className="mt-10 flex flex-wrap gap-3">
          <PrimaryCta href="/">{m.site_error_home({}, { locale })}</PrimaryCta>
          <SecondaryCta href="/docs">{m.site_error_docs({}, { locale })}</SecondaryCta>
        </div>
      </section>
    </SiteShell>
  );
}
