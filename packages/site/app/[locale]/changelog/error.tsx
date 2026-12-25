"use client";

/** The list could not render and has no stored copy: GitHub does not answer. */
import { ChangelogUnavailable } from "@/components/changelog/changelog-unavailable";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

export default function ChangelogError() {
  const locale = useSiteLocale();
  return <ChangelogUnavailable locale={locale} />;
}
