import { useEffect, useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { useLocale } from "@compozy/i18n/react";

import { BrowserApiError } from "../adapters/browser-http";
import { useBrowserRecentlyClosed } from "../hooks/use-browser-home";
import { useBrowserTabCommands } from "../hooks/use-browser-tab-commands";
import type { BrowserWindowOptions } from "../hooks/use-browser-window";
import { browserPageTitle } from "../lib/browser-address";
import { closedTabText, goneTabText, reopenBlock } from "../lib/browser-page-status";
import type { BrowserTab } from "../types";
import { BrowserViewportState } from "./browser-viewport-state";

export function isMissingTab(error: Error | null): error is BrowserApiError {
  return error instanceof BrowserApiError && error.code === "browser_tab_not_found";
}

interface MissingTabProps {
  app: BrowserWindowOptions;
  id: string;
  /** What this client last read of the tab. */
  tab: BrowserTab | undefined;
  error: BrowserApiError;
  onReturned: () => void;
}

/** A link to a tab that is not open. */
export function BrowserMissingTab(props: MissingTabProps) {
  const { app, error } = props;
  if (error.reason === "closed_by_page" && app.onClose)
    return <ClosedPopup onClose={app.onClose} />;
  // Without a reason, the daemon does not know this tab, so there is nothing to return.
  if (!error.reason)
    return (
      <BrowserViewportState
        state="closed"
        description={error.message}
        onBrowser={app.onOpenStart}
      />
    );
  return <ClosedTab {...props} />;
}

function ClosedPopup({ onClose }: { onClose: () => void }) {
  const requested = useRef(false);
  useEffect(() => {
    if (requested.current) return;
    requested.current = true;
    onClose();
  }, [onClose]);
  return null;
}

/** The daemon never returns a tab with one of these reasons, so the view offers no Reopen. */
const neverReturns = new Set<BrowserApiError["reason"]>(["profile_cleared", "session_deleted"]);

function ClosedTab({ app, id, tab, error, onReturned }: MissingTabProps) {
  const locale = useLocale();
  const [openedAt] = useState(Date.now);
  const { reopenTab } = useBrowserTabCommands(app);
  const listed = useBrowserRecentlyClosed(app, app.home ?? "").find(item => item.tab_id === id);
  const page = listed ?? tab;
  const secret = page?.browser_profile === "incognito";
  const facts = {
    reason: error.reason,
    title: page && browserPageTitle(page.title, page.url, locale),
    closedAt: listed?.closed_at,
  };
  const reopen = useMutation({ mutationFn: () => reopenTab(id), onSuccess: onReturned });
  const refused =
    reopen.error instanceof BrowserApiError && reopen.error.code === "browser_tab_not_reopenable";
  if (refused || secret || neverReturns.has(error.reason))
    return (
      <BrowserViewportState
        state="gone"
        description={goneTabText(reopenBlock(facts, { private: secret, now: openedAt }), locale)}
        onBrowser={app.onOpenStart}
      />
    );
  const text = closedTabText(facts, locale);
  return (
    <BrowserViewportState
      state="closed"
      title={text.title}
      description={reopen.error?.message ?? text.description}
      onRetry={app.readOnly ? undefined : () => reopen.mutate()}
      pending={reopen.isPending}
      onBrowser={app.onOpenStart}
    />
  );
}
