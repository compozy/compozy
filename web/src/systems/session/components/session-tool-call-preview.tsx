import type { ReactNode } from "react";

import type { BrowserToolStep } from "../lib/browser-tool-step";
import { SessionBrowserToolStep } from "./session-browser-tool-step";

/**
 * The object of a tool line, with where it is when the name alone does not say it. A page is the
 * subject of its line, so its name takes the full ink. The host keeps the quiet one.
 */
export function SessionToolCallPreview({
  title,
  detail,
  page,
  children,
}: {
  title?: string;
  detail: string | null;
  page: boolean;
  children: ReactNode;
}) {
  return (
    <span title={title}>
      {page ? <span className="font-medium text-fg">{children}</span> : children}
      {detail ? (
        <>
          {" "}
          <span className="text-transcript-meta text-muted-foreground">{detail}</span>
        </>
      ) : null}
    </span>
  );
}

/** A tool line. A browser call also gets its page link and its page image. */
export function SessionToolCallFrame({
  browserStep,
  children,
}: {
  browserStep: BrowserToolStep | null;
  children: ReactNode;
}) {
  if (!browserStep) return children;
  return <SessionBrowserToolStep step={browserStep}>{children}</SessionBrowserToolStep>;
}
