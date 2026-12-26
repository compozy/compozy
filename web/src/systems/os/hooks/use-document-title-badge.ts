import { useEffect } from "react";

import { reportDesktopAttentionBadge } from "../lib/desktop-shell-bridge";
import { applyTitleBadge, resetTitleBadge } from "../lib/document-title";

/**
 * Mirrors the cross-workspace needs-you count into the document title and, in
 * the desktop app, onto the app icon badge. Both are the bell's own count.
 *
 * The title and the shell are external systems, so writing them is exactly the
 * escape hatch `useEffect` exists for. They update while the app is
 * backgrounded — no focus, no permission prompt, no setup — and clear at zero
 * and on unmount.
 */
export function useDocumentTitleBadge(
  count: number,
  working = false,
  closeBehavior = "quit"
): void {
  useEffect(() => {
    applyTitleBadge(count);
    return resetTitleBadge;
  }, [count]);
  useEffect(() => {
    reportDesktopAttentionBadge(count, working, closeBehavior);
  }, [count, working, closeBehavior]);
  useEffect(() => () => reportDesktopAttentionBadge(0), []);
}
