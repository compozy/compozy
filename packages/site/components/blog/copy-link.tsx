"use client";
import * as m from "@compozy/i18n/messages/site_blog";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

import { Button } from "@compozy/ui";
import { Check, Link2 } from "@compozy/ui/icons";
import { useState } from "react";

import { sitePath } from "@/lib/site-locale";
import { absoluteUrl } from "@/lib/site-config";

export function CopyLink({ permalink }: { permalink: string }) {
  const locale = useSiteLocale();
  const [copied, setCopied] = useState(false);
  return (
    <Button
      variant="outline"
      onClick={() => {
        // Success shows only once the browser confirms the write; a blocked clipboard stays "Copy link".
        void navigator.clipboard?.writeText(absoluteUrl(sitePath(`${permalink}/`, locale))).then(
          () => setCopied(true),
          () => setCopied(false)
        );
      }}
    >
      {copied ? <Check /> : <Link2 />}
      {copied ? m.site_blog_copied({}, { locale }) : m.site_blog_copy({}, { locale })}
    </Button>
  );
}
