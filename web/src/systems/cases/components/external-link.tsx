/** A link to another tool. Only `http` and `https` open; any other URL is text that can be copied. */
import { ArrowUpRight } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { cn } from "@compozy/ui";

import { externalUrl } from "../lib/external-url";
import { UntrustedText } from "./untrusted-text";

export function ExternalLink({
  url,
  label,
  children,
  className,
}: {
  url: string | undefined;
  /**
   * Accessible name, which the destination host completes. The visible text is the content, or the
   * destination when there is none.
   */
  label?: string;
  children?: ReactNode;
  className?: string;
}) {
  if (!url) return null;
  const target = externalUrl(url);
  if (!target) {
    return (
      <UntrustedText className={cn("select-all text-muted-foreground", className)}>
        {url}
      </UntrustedText>
    );
  }
  return (
    <a
      aria-label={label ? `${label} (${target.host})` : undefined}
      className={cn(
        "inline-flex min-w-0 items-center gap-1 rounded-xs text-fg outline-none hover:underline focus-visible:shadow-focus-ring",
        className
      )}
      href={target.href}
      rel="noreferrer noopener"
      target="_blank"
      title={`${target.host}${target.rest}`}
    >
      {children ?? (
        <span className="min-w-0 truncate">
          <span className="font-medium">{target.host}</span>
          <span className="text-muted-foreground">{target.rest}</span>
        </span>
      )}
      {children && !label ? <span className="sr-only"> ({target.host})</span> : null}
      <ArrowUpRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
    </a>
  );
}
