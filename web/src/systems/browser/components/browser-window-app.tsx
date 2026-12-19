import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { Button, Empty } from "@compozy/ui";
import { Globe } from "@compozy/ui/icons";
import type { BrowserWindowAppProps } from "../types";
import { useBrowserTab } from "../hooks/use-browser-tabs";
import { browserKeys } from "../lib/query-keys";
import { BrowserStartView } from "./browser-start-view";
import { BrowserWorkspaceJournal } from "./browser-workspace-journal";
import { BrowserTabWindow } from "./browser-tab-window";
import { BrowserWindowSkeleton } from "./browser-window-skeleton";

export function BrowserWindowApp(props: BrowserWindowAppProps) {
  const key = JSON.stringify([...browserKeys.all(props), props.mode, props.tabId, props.readOnly]);
  if (props.mode === "journal") return <BrowserWorkspaceJournal key={key} {...props} />;
  if (props.mode === "tab" && props.tabId)
    return <TabBody key={key} app={props} id={props.tabId} />;
  return <BrowserStartView key={key} {...props} />;
}

function TabBody({ app, id }: { app: BrowserWindowAppProps; id: string }) {
  const locale = useLocale();

  const tab = useBrowserTab(app, id);
  if (tab.isPending) return <BrowserWindowSkeleton />;
  if (tab.error || !tab.data)
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-3">
        <Empty
          icon={Globe}
          title={m.browser_browser_tab_unavailable({}, { locale })}
          description={tab.error?.message}
        />
        <div className="flex gap-2">
          <Button variant="secondary" onClick={() => void tab.refetch()}>
            {m.browser_retry({}, { locale })}
          </Button>
          {app.onOpenStart && (
            <Button variant="ghost" onClick={app.onOpenStart}>
              {m.browser_browser_home({}, { locale })}
            </Button>
          )}
        </div>
      </div>
    );
  return <BrowserTabWindow app={app} tab={tab.data} />;
}
