import type { ReactNode } from "react";

import type { BrowserToolStep } from "../lib/browser-tool-step";
import { SessionBrowserToolStep } from "./session-browser-tool-step";

/** The object of a tool line, with where it is when the name alone does not say it. */
export function SessionToolCallPreview({
  title,
  detail,
  children,
}: {
  title?: string;
  detail: string | null;
  children: ReactNode;
}) {
  return (
    <span title={title}>
      {children}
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
