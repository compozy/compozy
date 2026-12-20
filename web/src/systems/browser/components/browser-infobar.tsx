import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { X } from "@compozy/ui/icons";
import { useState } from "react";
import type { BrowserWindowState } from "../hooks/use-browser-window";
import type { BrowserTab } from "../types";

function streamReason(tab: BrowserTab) {
  if (tab.runtime !== "headless") return;
  switch (tab.runtime_reason) {
    case "profile_lease":
      return "This tab shares the streamed browser with other tabs in this profile.";
    case "desktop_unavailable":
      return "The desktop app was unavailable when this tab opened. The page is streamed.";
    case "attach_failed":
      return "The browser could not start on this computer. The page is streamed.";
    case "unattended":
      return "This tab opened in the background. The page is streamed.";
    case "remote":
      return "This page streams from a Remote Computer.";
  }
}

export function BrowserWindowNotice({
  tab,
  view,
  stale,
}: {
  tab: BrowserTab;
  view: BrowserWindowState;
  stale?: boolean;
}) {
  const [dismissed, setDismissed] = useState(false);
  if (stale)
    return (
      <BrowserInfobar text="Could not refresh this tab." label="Retry" action={view.refresh} />
    );
  if (view.notice) return <BrowserInfobar {...view.notice} />;
  const text = streamReason(tab);
  if (!text || dismissed || tab.vault_tainted) return null;
  const { chrome } = view;
  const canSwitch =
    chrome.canUseDesktop &&
    !chrome.incognito &&
    !chrome.remote &&
    !chrome.viewer &&
    tab.runtime_reason !== "remote";
  return (
    <BrowserInfobar
      text={text}
      label="Use this computer"
      action={canSwitch ? () => chrome.more("switch") : undefined}
      pending={chrome.locked || view.profileAction.isPending}
      dismiss={() => setDismissed(true)}
    />
  );
}

export interface BrowserNotice {
  text: string;
  label?: string;
  action?: () => void;
  dismiss?: () => void;
  dismissLabel?: string;
  pending?: boolean;
}
export function BrowserInfobar({
  text,
  label,
  action,
  dismiss,
  dismissLabel,
  pending,
}: BrowserNotice) {
  return (
    <div className="flex shrink-0 items-center gap-2 border-b border-line bg-sunken px-3 py-1 text-small-body">
      <span role="status" className="min-w-0 flex-1 wrap-anywhere">
        {text}
      </span>
      {label && action && (
        <Button variant="secondary" size="sm" disabled={pending} onClick={action}>
          {label}
        </Button>
      )}
      {dismiss &&
        (dismissLabel ? (
          <Button variant="ghost" size="sm" disabled={pending} onClick={dismiss}>
            {dismissLabel}
          </Button>
        ) : (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="quiet"
                  size="icon-sm"
                  aria-label="Dismiss notice"
                  onClick={dismiss}
                />
              }
            >
              <X />
            </TooltipTrigger>
            <TooltipContent>Dismiss notice</TooltipContent>
          </Tooltip>
        ))}
    </div>
  );
}
