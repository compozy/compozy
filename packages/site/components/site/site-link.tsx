"use client";

import Link from "next/link";
import type { ComponentProps } from "react";
import { sitePath } from "@/lib/site-locale";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

export default function SiteLink({ href, ...props }: ComponentProps<typeof Link>) {
  const locale = useSiteLocale();
  const target = typeof href === "string" ? sitePath(href, locale) : href;
  return <Link {...props} href={target} />;
}
