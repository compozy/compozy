"use client";
import * as m from "@compozy/i18n/messages/site_error";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** The root render failure, set like the site's 404: the marketing shell, a label, a headline. */
import { Button, cn } from "@compozy/ui";

import { CONTAINER } from "@/components/site/layout";
import { H1, Lead, PrimaryCta, Small } from "@/components/site/primitives";
import { SiteShell } from "@/components/site/site-shell";

export default function Error({
  error,
  retry,
}: {
  error: Error & { digest?: string };
  retry: () => void;
}) {
  const locale = useSiteLocale();
  const detail = error.digest
    ? m.site_error_digest({ digest: error.digest }, { locale })
    : m.site_error_runtime({}, { locale });

  return (
    <SiteShell>
      <section
        className={cn(CONTAINER, "flex flex-1 flex-col justify-center pt-40 pb-32 md:pt-48")}
      >
        <Small className="font-mono text-destructive">{m.site_error_render({}, { locale })}</Small>
        <div className="mt-5 max-w-[760px]">
          <H1>{m.site_error_recoverable({}, { locale })}</H1>
          <Lead className="max-w-[560px]">{m.site_error_description({}, { locale })}</Lead>
        </div>
        <Small className="mt-6 font-mono">{detail}</Small>
        <div className="mt-10 flex flex-wrap gap-3">
          <PrimaryCta href="/">{m.site_error_home({}, { locale })}</PrimaryCta>
          <Button
            variant="outline"
            size="cta-lg"
            onClick={retry}
            className="h-[52px] border-site-light-150 bg-site-light-030 px-7 text-[15.5px]"
          >
            {m.site_error_retry({}, { locale })}
          </Button>
        </div>
      </section>
    </SiteShell>
  );
}
