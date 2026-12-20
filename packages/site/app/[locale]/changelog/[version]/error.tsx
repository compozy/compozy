"use client";

/**
 * A release page that could not render. The page throws when GitHub is unavailable so a cached
 * page is never replaced by an error state; this says so in plain words and points to GitHub.
 */
import * as m from "@compozy/i18n/messages/site_changelog";
import { Button, cn } from "@compozy/ui";

import { useSiteLocale } from "@/components/site/hooks/use-site-locale";
import { CONTAINER } from "@/components/site/layout";
import { H1, Lead, PrimaryCta, SecondaryCta, Small } from "@/components/site/primitives";
import { COMPOZY_REPOSITORY } from "@/lib/changelog/types";

export default function ChangelogReleaseError({ retry }: { retry: () => void }) {
  const locale = useSiteLocale();
  return (
    <section className={cn(CONTAINER, "flex flex-1 flex-col justify-center pt-40 pb-32 md:pt-48")}>
      <Small className="font-mono text-warning">{m.site_changelog_title({}, { locale })}</Small>
      <div className="mt-5 max-w-[760px]">
        <H1>{m.site_changelog_load_failed({}, { locale })}</H1>
        <Lead className="max-w-[560px]">
          {m.site_changelog_reason({}, { locale })} {m.site_changelog_recovery({}, { locale })}
        </Lead>
      </div>
      <div className="mt-10 flex flex-wrap gap-3">
        <PrimaryCta href={`${COMPOZY_REPOSITORY.url}/releases`}>
          {m.site_changelog_github_releases({}, { locale })}
        </PrimaryCta>
        <Button
          variant="outline"
          size="cta-lg"
          onClick={retry}
          className="h-[52px] border-site-light-150 bg-site-light-030 px-7 text-[15.5px]"
        >
          {m.site_changelog_retry({}, { locale })}
        </Button>
        <SecondaryCta href="/changelog">
          {m.site_changelog_all_releases({}, { locale })}
        </SecondaryCta>
      </div>
    </section>
  );
}
