import { useState, type ReactNode } from "react";
import { useLocale } from "@compozy/i18n/react";
import { createTopbarSlotStore, TopbarSlotProvider } from "@compozy/ui";

import { useBrowserCloseFailure } from "../hooks/use-browser-close-failure";
import type { BrowserWindowOptions } from "../hooks/use-browser-window";
import { browserPageTitle } from "../lib/browser-address";
import { browserKeys } from "../lib/query-keys";
import { BrowserCloseNotice } from "./browser-infobar";
import { BrowserSavedTab } from "./browser-saved-tab";
import { BrowserStartView } from "./browser-start-view";
import { BrowserWindowHead } from "./browser-window-strip";
import { BrowserWorkspaceJournal } from "./browser-workspace-journal";

export function BrowserWindowApp(props: BrowserWindowOptions) {
  // A new Start puts the focus in its address field.
  const [starts, setStarts] = useState(0);
  const key = JSON.stringify([...browserKeys.all(props), props.mode, props.tabId, props.readOnly]);
  if (props.mode === "journal") return <BrowserWorkspaceJournal key={key} {...props} />;
  const page = props.mode === "tab" && props.tabId;
  return (
    <BrowserFrame
      app={props}
      onEmptied={() => {
        setStarts(count => count + 1);
        props.onNewTab?.();
      }}
    >
      {page ? <TabCloseNotice app={props} /> : null}
      {page ? (
        <BrowserSavedTab key={key} app={props} id={page} />
      ) : (
        <BrowserStartView key={key + starts} {...props} />
      )}
    </BrowserFrame>
  );
}

/** One Browser: its strip stays in the window head while the page or Start below it changes. */
function BrowserFrame({
  app,
  onEmptied,
  children,
}: {
  app: BrowserWindowOptions;
  /** The focused tab closed and the strip has no other. */
  onEmptied: () => void;
  children: ReactNode;
}) {
  // The head shows what the view publishes, together with the strip.
  const [view] = useState(createTopbarSlotStore);
  return (
    <>
      <BrowserWindowHead app={app} view={view} onEmptied={onEmptied} />
      <TopbarSlotProvider store={view}>{children}</TopbarSlotProvider>
    </>
  );
}

/** The tabs that returned to the strip because they could not close. Start has its own message. */
function TabCloseNotice({ app }: { app: BrowserWindowOptions }) {
  const locale = useLocale();
  const failure = useBrowserCloseFailure(
    app,
    app.home ?? "",
    app.visible !== false && !app.readOnly,
    app.onOpenTab
  );
  if (!failure) return null;
  return (
    <BrowserCloseNotice
      titles={failure.tabs.map(tab => browserPageTitle(tab.title, tab.url, locale))}
      onRetry={failure.retry}
      onDismiss={failure.dismiss}
    />
  );
}
