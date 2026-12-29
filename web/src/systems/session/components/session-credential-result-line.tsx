import { useLocale } from "@compozy/i18n/react";
import { cn, StateGlyph } from "@compozy/ui";
import { useEffect, useEffectEvent } from "react";

import { credentialClosedText } from "@/systems/credentials";

import type { SessionCredentialItem } from "../lib/session-credential-requests";

const RESULT_VISIBLE_MS = 8_000;

/** How one request ended, for a short time. */
export function SessionCredentialResultLine({
  item,
  title,
  onLeave,
  className,
}: {
  item: SessionCredentialItem;
  title: string;
  onLeave: () => void;
  className?: string;
}) {
  const locale = useLocale();
  const leave = useEffectEvent(onLeave);
  useEffect(() => {
    const timer = window.setTimeout(() => leave(), RESULT_VISIBLE_MS);
    return () => window.clearTimeout(timer);
  }, []);
  return (
    <p
      className={cn(
        "flex min-h-10 shrink-0 items-center gap-2.5 px-3 py-1.75 text-transcript-meta text-fg-2",
        className
      )}
      data-status={item.request.status}
      data-testid={`session-credential-result-${item.request.request_id}`}
    >
      <StateGlyph state={item.request.status === "approved" ? "done" : "stopped"} />
      <span className="min-w-0 truncate font-medium text-fg-strong">{title}</span>
      <span className="min-w-0 wrap-anywhere">{credentialClosedText(item.request, locale)}</span>
    </p>
  );
}
