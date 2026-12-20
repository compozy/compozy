/** A version the changelog does not list, set like the site's 404 inside the changelog shell. */
"use client";
import * as changelog from "@compozy/i18n/messages/site_changelog";
import * as m from "@compozy/i18n/messages/site_error";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

import { cn } from "@compozy/ui";

import { CONTAINER } from "@/components/site/layout";
import { H1, Lead, PrimaryCta, SecondaryCta, Small } from "@/components/site/primitives";
import { CHANGELOG_CUTOFF_TAG, COMPOZY_REPOSITORY } from "@/lib/changelog/types";

export default function ChangelogReleaseNotFound() {
  const locale = useSiteLocale();
  return (
    <section className={cn(CONTAINER, "flex flex-1 flex-col justify-center pt-40 pb-32 md:pt-48")}>
      <Small className="font-mono text-brand-strong">{m.site_error_unknown({}, { locale })}</Small>
      <div className="mt-5 max-w-[760px]">
        <H1>{m.site_error_unlisted({}, { locale })}</H1>
        <Lead className="max-w-[560px]">
          {m.site_error_cutoff({ version: CHANGELOG_CUTOFF_TAG }, { locale })}
        </Lead>
      </div>
      <div className="mt-10 flex flex-wrap gap-3">
        <PrimaryCta href="/changelog">{m.site_error_browse({}, { locale })}</PrimaryCta>
        <SecondaryCta href={`${COMPOZY_REPOSITORY.url}/releases`}>
          {changelog.site_changelog_github_releases({}, { locale })}
        </SecondaryCta>
      </div>
    </section>
  );
}
