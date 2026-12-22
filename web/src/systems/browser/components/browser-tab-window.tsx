import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Pill, Progress, useTopbarSlot } from "@compozy/ui";
import { BrowserPageContext, useBrowserPageFocus } from "../hooks/use-browser-page-events";
import { ProfileActionDialog } from "./browser-page-prompts";
import { BrowserControlBanner } from "./browser-control-banner";
import { BrowserWindowNotice } from "./browser-infobar";
import {
  useBrowserWindow,
  useBrowserShortcuts,
  type BrowserWindowOptions,
} from "../hooks/use-browser-window";
import type { BrowserTab } from "../types";

import { BrowserPageArea } from "./browser-page-area";
import { BrowserPageToolbar } from "./browser-page-toolbar";
import { BrowserTabDrawer } from "./browser-tab-drawer";

type WindowProps = { app: BrowserWindowOptions; tab: BrowserTab };
export function BrowserTabWindow({ app, tab }: WindowProps) {
  const locale = useLocale();

  const view = useBrowserWindow(app, tab);
  const addressRef = useBrowserShortcuts(app, tab, view);
  const { page, takeControl } = useBrowserPageFocus(
    view.takeControl,
    view.desktop && view.chrome.canUseDesktop ? tab.tab_id : undefined
  );
  useTopbarSlot({
    tabLabel: app.windowTitle,
    status: tab.vault_tainted ? (
      <Pill>{m.browser_vault_protected({}, { locale })}</Pill>
    ) : view.remote ? (
      <Pill form="plain">{m.browser_streamed({}, { locale })}</Pill>
    ) : undefined,
    toolbar: <BrowserPageToolbar app={app} tab={tab} view={view} addressRef={addressRef} />,
  });
  return (
    <>
      {view.chrome.loading && (
        <Progress
          aria-label={m.browser_loading_page({}, { locale })}
          value={null}
          className="relative z-10 -mb-0.5 shrink-0 [&_[data-slot=progress-track]]:h-0.5 [&_[data-slot=progress-indicator]]:w-full motion-safe:animate-pulse"
        />
      )}
      <BrowserControlBanner view={view} app={app} tab={tab} onTake={() => void takeControl()} />
      <BrowserWindowNotice
        key={tab.runtime + ":" + tab.runtime_reason}
        tab={tab}
        view={view}
        stale={app.stale}
      />
      <BrowserTabDrawer
        scope={app}
        tab={tab}
        readOnly={app.readOnly}
        open={view.drawer}
        onClose={() => view.setDrawer(false)}
        onOpenJournal={() =>
          app.onOpenJournal(tab.browser_profile === "incognito" ? undefined : tab.tab_id)
        }
      >
        <BrowserPageContext value={view.pageEvents}>
          <BrowserPageArea
            app={app}
            tab={tab}
            view={view}
            page={page}
            onTake={() => void takeControl()}
          />
        </BrowserPageContext>
      </BrowserTabDrawer>
      {view.confirm && <ProfileActionDialog app={app} tab={tab} view={view} />}
    </>
  );
}
