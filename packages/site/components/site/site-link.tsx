"use client";

import Link from "next/link";
import { useState, type ComponentProps } from "react";
import { sitePath } from "@/lib/site-locale";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

export default function SiteLink({ href, ...props }: ComponentProps<typeof Link>) {
  const locale = useSiteLocale();
  const target = typeof href === "string" ? sitePath(href, locale) : href;
  return <Link {...props} href={target} />;
}

/**
 * A link that prefetches when the reader points at it or focuses it. A normal link prefetches as
 * soon as it is visible: the docs sidebar alone sent about 70 requests for each page.
 */
export function IntentLink(
  props: Omit<ComponentProps<typeof SiteLink>, "prefetch" | "onPointerEnter" | "onFocus">
) {
  const [intent, setIntent] = useState(false);
  return (
    <SiteLink
      {...props}
      prefetch={intent ? null : false}
      onPointerEnter={() => setIntent(true)}
      onFocus={() => setIntent(true)}
    />
  );
}
