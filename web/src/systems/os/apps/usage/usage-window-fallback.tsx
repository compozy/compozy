import { ProviderUsagePanelSkeleton } from "@/systems/provider-usage/skeleton";

import { USAGE_WINDOW_FRAME } from "./usage-window-frame";

/**
 * The Usage window's body while its code loads: the content column and the panel's loading shape
 * (title, head actions, rows, foot) the window shows while its first read is
 * out, so the two are one continuous frame.
 */
export function UsageWindowFallback() {
  return (
    <div className={USAGE_WINDOW_FRAME}>
      <ProviderUsagePanelSkeleton className="flex-1" wide />
    </div>
  );
}
