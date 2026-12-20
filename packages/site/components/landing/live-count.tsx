"use client";
import * as m from "@compozy/i18n/messages/site_landing";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** Live numbers on the landing: they count up once loaded and show a dash while the source is unavailable. */
import { useGithubStarCount } from "@/components/site/hooks/use-github-star-count";
import { CountUp } from "@/components/site/motion";

export function LiveCount({ value }: { value: number | null }) {
  const locale = useSiteLocale();
  return value === null ? (
    <span aria-label={m.site_landing_unavailable({}, { locale })}>—</span>
  ) : (
    <CountUp value={value} />
  );
}

/** Stargazers of compozy/compozy, shared with the header's star button. */
export function LiveStars() {
  return <LiveCount value={useGithubStarCount()} />;
}
