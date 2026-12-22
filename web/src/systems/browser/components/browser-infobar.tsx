import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { X } from "@compozy/ui/icons";
import { useState } from "react";
import type { BrowserWindowState } from "../hooks/use-browser-window";
import type { BrowserTab } from "../types";

function streamReason(tab: BrowserTab, locale: Locale = getLocale()) {
  if (tab.runtime !== "headless") return;
  switch (tab.runtime_reason) {
    case "desktop_unavailable":
      return m.browser_the_desktop_app_was_unavailable_when_this_tab({}, { locale });
    case "attach_failed":
      return m.browser_the_browser_could_not_start_on_this_computer({}, { locale });
    case "remote":
      return m.browser_this_page_streams_from_a_remote_computer({}, { locale });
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
  const locale = useLocale();

  const [dismissed, setDismissed] = useState(false);
  if (stale)
    return (
      <BrowserInfobar
        text={m.browser_could_not_refresh_this_tab({}, { locale })}
        label={m.browser_retry({}, { locale })}
        action={view.refresh}
      />
    );
  if (view.refusedCopy) return <BrowserClipboardNotice {...view.refusedCopy} />;
  if (view.notice) return <BrowserInfobar {...view.notice} />;
  const text = streamReason(tab, locale);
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
      label={m.browser_use_this_computer({}, { locale })}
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
  const locale = useLocale();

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
                  aria-label={m.browser_dismiss_notice({}, { locale })}
                  onClick={dismiss}
                />
              }
            >
              <X />
            </TooltipTrigger>
            <TooltipContent>{m.browser_dismiss_notice({}, { locale })}</TooltipContent>
          </Tooltip>
        ))}
    </div>
  );
}

/** The manual step when the operator's browser does not let the page copy. */
export function BrowserClipboardNotice({
  onCopy,
  onDismiss,
  pending,
}: {
  onCopy: () => void;
  onDismiss: () => void;
  pending?: boolean;
}) {
  const locale = useLocale();

  return (
    <BrowserInfobar
      text={m.browser_your_browser_refused_access_to_the_clipboard({}, { locale })}
      label={m.browser_copy({}, { locale })}
      action={onCopy}
      dismiss={onDismiss}
      pending={pending}
    />
  );
}

/** The tabs that returned because the daemon could not close them. */
export function BrowserCloseNotice({
  titles,
  onRetry,
  onDismiss,
}: {
  titles: readonly string[];
  onRetry: () => void;
  onDismiss: () => void;
}) {
  const locale = useLocale();

  if (!titles.length) return null;
  const text =
    titles.length === 1
      ? m.browser_title_could_not_close(
          { title: titles[0] || m.browser_untitled_page({}, { locale }) },
          { locale }
        )
      : m.browser_count_tabs_could_not_close(
          { count: titles.length.toLocaleString(locale) },
          { locale }
        );
  return (
    <BrowserInfobar
      text={text}
      label={m.browser_try_again({}, { locale })}
      action={onRetry}
      dismiss={onDismiss}
    />
  );
}
