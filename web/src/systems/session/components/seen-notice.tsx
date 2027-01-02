import { cn } from "@compozy/ui";
import type { ReactNode } from "react";

import { useNoticeSeen } from "../hooks/use-notice-seen";
import type { SessionNotice } from "../lib/session-notice";

/** Holds what shows one notice, and stops its phone alert when the person sees it here. */
export function SeenNotice({
  notice,
  className,
  children,
}: {
  /** Absent for content that alerts no phone. */
  notice: SessionNotice | undefined;
  className?: string;
  children: ReactNode;
}) {
  const ref = useNoticeSeen(notice);
  return (
    <div className={cn("flex min-w-0 flex-col gap-5 empty:hidden", className)} ref={ref}>
      {children}
    </div>
  );
}
