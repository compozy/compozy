"use client";
import * as m from "@compozy/i18n/messages/docs_ui";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

import { Button, cn } from "@compozy/ui";
import { Check, Copy } from "@compozy/ui/icons";
import { useEffect, useRef, useState } from "react";

const cache = new Map<string, string>();
const RESET_DELAY_MS = 1500;
type CopyResult = "copied" | "failed";

export interface LLMCopyButtonProps {
  markdownUrl: string;
}

async function copyMarkdown(markdownUrl: string): Promise<CopyResult> {
  try {
    const cached = cache.get(markdownUrl);
    if (cached !== undefined) {
      await navigator.clipboard.writeText(cached);
      return "copied";
    }

    const response = await fetch(markdownUrl);
    if (!response.ok) {
      return "failed";
    }

    const content = await response.text();
    cache.set(markdownUrl, content);
    await navigator.clipboard.writeText(content);
    return "copied";
  } catch {
    return "failed";
  }
}

export function LLMCopyButton({ markdownUrl }: LLMCopyButtonProps) {
  const locale = useSiteLocale();
  const [copyPending, setCopyPending] = useState(false);
  const [copyState, setCopyState] = useState<"idle" | CopyResult>("idle");
  const pendingRef = useRef(false);
  const resetTimeoutRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (resetTimeoutRef.current) {
        window.clearTimeout(resetTimeoutRef.current);
      }
    };
  }, []);

  const scheduleReset = (state: CopyResult) => {
    if (resetTimeoutRef.current) {
      window.clearTimeout(resetTimeoutRef.current);
    }
    setCopyState(state);
    resetTimeoutRef.current = window.setTimeout(() => {
      setCopyState("idle");
      resetTimeoutRef.current = null;
    }, RESET_DELAY_MS);
  };

  const onClick = () => {
    if (pendingRef.current) {
      return;
    }

    pendingRef.current = true;
    setCopyPending(true);
    void copyMarkdown(markdownUrl)
      .then(scheduleReset)
      .finally(() => {
        pendingRef.current = false;
        setCopyPending(false);
      });
  };

  const copied = copyState === "copied";
  const failed = copyState === "failed";
  const label = failed
    ? m.docs_ui_copy_again({}, { locale })
    : copied
      ? m.docs_ui_copied({}, { locale })
      : m.docs_ui_copy({}, { locale });
  const dataState = copied ? "copied" : failed ? "failed" : undefined;

  return (
    <Button
      type="button"
      aria-live="polite"
      className={cn("h-8 gap-2 rounded-[10px] px-3 text-[13px]", failed && "text-destructive")}
      data-copy-state={dataState}
      disabled={copyPending}
      size="sm"
      variant="outline"
      onClick={onClick}
    >
      {copied ? <Check aria-hidden className="text-brand-strong" /> : <Copy aria-hidden />}
      {label}
    </Button>
  );
}
