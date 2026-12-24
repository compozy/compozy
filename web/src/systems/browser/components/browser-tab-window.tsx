import { useTopbarSlot } from "@compozy/ui";
import { useBrowserControlState } from "../hooks/use-browser-control-state";
import { BrowserPageContext, useBrowserPageFocus } from "../hooks/use-browser-page-events";
import { ProfileActionDialog } from "./browser-page-prompts";
import { BrowserControlStrip } from "./browser-control-strip";
import { BrowserWindowNotice } from "./browser-infobar";
import { BrowserLoadProgress } from "./browser-load-progress";
import {
  useBrowserWindow,
  useBrowserShortcuts,
  type BrowserWindowOptions,
} from "../hooks/use-browser-window";
import type { BrowserTab } from "../types";

import { BrowserPageArea } from "./browser-page-area";
import { BrowserPageToolbar } from "./browser-page-toolbar";
import { BrowserTabDrawer } from "./browser-tab-drawer";
import { DesktopWindowLayer } from "./desktop-layers";

type WindowProps = { app: BrowserWindowOptions; tab: BrowserTab };
export function BrowserTabWindow({ app, tab }: WindowProps) {
  const view = useBrowserWindow(app, tab);
  const addressRef = useBrowserShortcuts(app, tab, view);
  const nativeTabId = view.desktop && view.chrome.canUseDesktop ? tab.tab_id : undefined;
  const { page, takeControl } = useBrowserPageFocus(app, tab, view.takeControl, nativeTabId);
  const onTake = () => void takeControl();
  const { chip, strip } = useBrowserControlState(app, tab, view, onTake);
  useTopbarSlot({
    toolbar: (
      <BrowserPageToolbar
        app={app}
        tab={tab}
        view={view}
        addressRef={addressRef}
        control={chip}
        loadStage={view.loadStage}
      />
    ),
  });
  return (
    <DesktopWindowLayer nativeTabId={nativeTabId}>
      <BrowserLoadProgress stage={view.loadStage} />
      {strip && <BrowserControlStrip {...strip} />}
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
          <BrowserPageArea app={app} tab={tab} view={view} page={page} onTake={onTake} />
        </BrowserPageContext>
      </BrowserTabDrawer>
      {view.confirm && <ProfileActionDialog app={app} tab={tab} view={view} />}
    </DesktopWindowLayer>
  );
}
