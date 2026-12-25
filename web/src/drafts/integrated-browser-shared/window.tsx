import { BrowserDownloads } from "@/systems/browser/components/browser-downloads";
import {
  downloadFixtures,
  fixtureAction,
  noticeFixtures,
  viewportFixtures,
} from "@/systems/browser/mocks/browser-window-fixtures";
import type { BrowserChipProps } from "@/systems/browser/hooks/use-browser-control-state";
import { BrowserControlStrip } from "@/systems/browser/components/browser-control-strip";
import { BrowserViewportState } from "@/systems/browser/components/browser-viewport-state";
import { BrowserInfobar } from "@/systems/browser/components/browser-infobar";
import { useEffect, useState, type ReactNode } from "react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Pill,
  Progress,
  ResizableDrawer,
  cn,
  useTopbarSlot,
} from "@compozy/ui";
import { Globe, MousePointerClick } from "@compozy/ui/icons";
import { useBrowserTab, type TabScene } from "./hooks/use-browser-tab";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { BrowserJournalPage } from "@/systems/browser/components/browser-journal-page";
import { journalFixture } from "@/systems/browser/mocks/browser-journal";
import { Desk } from "./desk";
import { StorePage } from "./checkout";
import { BrowserChromeBar } from "@/systems/browser/components/browser-chrome-bar";
import { FindBar } from "./chrome";
import { visit } from "./navigation";
import { BrowserStartPage } from "@/systems/browser/components/browser-start-page";
import { startFixture } from "@/systems/browser/mocks/browser-start";

type Props = TabScene & {
  children?: ReactNode;
  split?: boolean;
  onClose?: () => void;
};

export function BrowserScene(props: Props) {
  return (
    <Desk count={props.state === "empty" ? 0 : undefined} pending={props.state === "login"}>
      <BrowserWindow {...props} />
    </Desk>
  );
}

export function BrowserWindow(props: Props) {
  return (
    <OsWindowSurface
      glyph={<Globe className="size-4" />}
      title="Browser"
      className="min-w-0"
      onClose={props.onClose ?? (() => visit("desk"))}
      onUnsplit={props.split ? () => visit("tab", "desktop") : undefined}
    >
      <TabContent {...props} />
    </OsWindowSurface>
  );
}

function Cursor() {
  const [idle, setIdle] = useState(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setIdle(true), 700);
    return () => window.clearTimeout(timer);
  }, []);
  return (
    <div
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute top-1/2 left-2/3 text-info transition-all duration-150",
        idle && "opacity-35"
      )}
    >
      {!idle && <span className="absolute size-5 animate-ping rounded-full border border-info" />}
      <MousePointerClick className="size-5 fill-canvas" />
      <Pill tone="info" className="ml-4 bg-elevated">
        Atlas
      </Pill>
    </div>
  );
}

function TabContent({ state, viewer, mode, children, initialAddress }: Props) {
  const [drawerWidth, setDrawerWidth] = useState(420);
  const tab = useBrowserTab({ state, viewer, mode, initialAddress });
  const {
    url,
    profile,
    locked,
    active,
    loading,
    desktop,
    remote,
    devtools,
    zoom,
    setZoom,
    appearance,
    setAppearance,
    drawer,
    setDrawer,
    back,
    forward,
    navigate,
    reload,
    more,
  } = tab;
  useTopbarSlot({
    toolbar: (
      <BrowserChromeBar
        onClose={() => visit("desk")}
        downloads={
          state === "downloads" ? (
            <BrowserDownloads
              items={downloadFixtures}
              onClear={() => visit("tab", "ready")}
              onSave={fixtureAction}
            />
          ) : undefined
        }
        control={controlChip(tab, viewer || state === "viewer", state === "transfer")}
        protectedPage={tab.tainted}
        incognito={profile === "Incognito"}
        canUseDesktop={!remote}
        url={url}
        profile={profile}
        locked={locked}
        active={active}
        viewer={viewer}
        loading={loading || state === "loading"}
        desktop={desktop && !remote}
        remote={remote}
        devtools={devtools}
        zoom={zoom}
        setZoom={setZoom}
        appearance={appearance}
        setAppearance={setAppearance}
        drawer={drawer}
        device={mode === "devices" && state !== "fill"}
        annotating={mode === "annotate"}
        back={back}
        forward={forward}
        navigate={navigate}
        reload={reload}
        more={more}
      />
    ),
  });

  return (
    <>
      {(loading || state === "loading") && (
        <Progress
          aria-label="Loading page"
          value={null}
          className="[&_[data-slot=progress-track]]:h-0.5"
        />
      )}
      {state !== "transfer" && !viewer && state !== "viewer" && <ControlBanner tab={tab} />}
      <PageNotice state={state} />
      <ResizableDrawer
        title="Journal"
        open={drawer}
        onOpenChange={setDrawer}
        width={drawerWidth}
        onWidthChange={setDrawerWidth}
        content={<BrowserJournalPage {...journalFixture(state, viewer)} />}
      >
        <PageSurface tab={tab} viewer={viewer}>
          {state === "closed" || state === "failed" ? (
            <BrowserViewportState {...viewportFixtures[state]} />
          ) : (
            children
          )}
        </PageSurface>
      </ResizableDrawer>
      <RuntimeDialog tab={tab} />
    </>
  );
}

type Tab = ReturnType<typeof useBrowserTab>;
type TabView = { tab: Tab; viewer: boolean };

const dismissNotice = () => visit("tab", "ready");

function PageNotice({ state }: { state: string }) {
  if (state !== "popup" && state !== "reconnecting") return null;
  return (
    <BrowserInfobar {...noticeFixtures[state]} action={dismissNotice} dismiss={dismissNotice} />
  );
}
/** The chip of the toolbar. A sign-in and DevTools use the strip above the page. */
function controlChip(tab: Tab, viewer: boolean, moving: boolean): BrowserChipProps | undefined {
  if (moving) return { state: "transfer", agent: "Atlas" };
  if (viewer) return { state: "viewer", agent: "Atlas" };
  if (tab.pending || tab.devtools) return undefined;
  const move = () => tab.setOwner(tab.watching ? "You" : "Atlas");
  if (tab.owner === "Atlas") return { state: "agent", agent: "Atlas", onAction: move };
  if (tab.owner === "You") return { state: "you", agent: "Atlas", onAction: move };
}
function ControlBanner({ tab }: { tab: Tab }) {
  if (!tab.pending && !tab.devtools) return null;
  return (
    <BrowserControlStrip
      state={tab.pending ? "login" : "devtools"}
      agent="Atlas"
      host="staging.northstar.example"
      onAction={() => {
        if (tab.pending) visit("login", "resolved");
        else tab.setDevtools(false);
      }}
      onCancel={() => visit("login", "canceled")}
    />
  );
}
function PageSurface({ tab, viewer, children }: TabView & { children: ReactNode }) {
  const { stage, tainted, find, query, setQuery, setFind } = tab;
  if (stage) return <BrowserStartPage {...startFixture(stage, viewer)} />;
  if (tainted) return <BrowserViewportState state="protected" />;
  return (
    <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
      {children ?? <TabPreview tab={tab} />}
      {find && <FindBar query={query} onChange={setQuery} close={() => setFind(false)} />}
    </div>
  );
}

function TabPreview({ tab }: { tab: Tab }) {
  const { desktop, appearance, zoom, url, locked, owner } = tab;
  return (
    <div className="min-h-0 flex-1 overflow-auto" data-surface={desktop ? "desktop" : "headless"}>
      <div
        className={cn("min-h-full bg-canvas", appearance.toLowerCase())}
        data-theme={appearance === "System" ? undefined : appearance.toLowerCase()}
        style={{ zoom: zoom / 100 }}
      >
        <StorePage key={url} url={url} disabled={locked} cursor={owner === "Atlas" && <Cursor />} />
      </div>
    </div>
  );
}

function RuntimeDialog({ tab }: { tab: Tab }) {
  const { dialog, setDialog, setDesktop, desktop, setDevtools } = tab;
  return (
    <Dialog open={dialog === "switch"} onOpenChange={open => !open && setDialog("")}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Switch all tabs in this browser profile?</DialogTitle>
          <DialogDescription>
            Cookies transfer to the new browser. Local storage and IndexedDB stay here.
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="ghost" onClick={() => setDialog("")}>
            Cancel
          </Button>
          <Button
            onClick={() => {
              setDesktop(!desktop);
              setDevtools(false);
              setDialog("");
            }}
          >
            Switch browser
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
