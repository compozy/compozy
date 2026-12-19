import { useEffect, useState, type ReactNode } from "react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Empty,
  Pill,
  Progress,
  Spinner,
  ResizableDrawer,
  cn,
  useTopbarSlot,
} from "@compozy/ui";
import { Globe, Lock, MousePointerClick, ShieldCheck, WifiOff } from "@compozy/ui/icons";
import { useBrowserTab, type TabScene } from "./hooks/use-browser-tab";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { BrowserJournalPage } from "@/systems/browser/components/browser-journal-page";
import { journalFixture } from "@/systems/browser/mocks/browser-journal";
import { Desk } from "./desk";
import { StorePage } from "./checkout";
import { BrowserChromeRow, FindBar } from "./chrome";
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
    status: <BrowserStatus tab={tab} viewer={viewer} state={state} />,
    toolbar: (
      <BrowserChromeRow
        key={url}
        url={url}
        profile={profile}
        locked={locked}
        active={active}
        viewer={viewer}
        loading={loading}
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
      {loading && (
        <Progress
          aria-label="Loading page"
          value={38}
          className="[&_[data-slot=progress-track]]:h-0.5"
        />
      )}
      <ControlBanner tab={tab} viewer={viewer} />
      <ResizableDrawer
        title="Journal"
        open={drawer}
        onOpenChange={setDrawer}
        width={drawerWidth}
        onWidthChange={setDrawerWidth}
        content={<BrowserJournalPage {...journalFixture(state, viewer)} />}
      >
        <PageSurface tab={tab} viewer={viewer}>
          {children}
        </PageSurface>
      </ResizableDrawer>
      <RuntimeDialog tab={tab} />
    </>
  );
}

type Tab = ReturnType<typeof useBrowserTab>;
type TabView = { tab: Tab; viewer: boolean };

function BrowserStatus({ tab, viewer, state }: TabView & { state: string }) {
  const { tainted, devtools, remote, reconnect, active, desktop } = tab;
  return (
    <div className="flex items-center gap-2">
      {viewer && <Pill>Read-only</Pill>}
      {tainted && (
        <Pill title="Agent scripts are blocked. Captures hide secret values.">
          <ShieldCheck className="size-3" />
          Vault protected
        </Pill>
      )}
      {devtools && <Pill tone="info">DevTools open · Automation paused</Pill>}
      {remote && (
        <Pill tone={state === "degraded" ? "warning" : "info"}>
          Mac Studio ·{" "}
          {reconnect
            ? "Reconnecting"
            : state === "degraded"
              ? "6 fps · 720 px"
              : "15 fps · 1,440 px"}
        </Pill>
      )}
      {active && !remote && <Pill form="plain">{desktop ? "Desktop" : "Headless"}</Pill>}
    </div>
  );
}

function ControlBanner({ tab, viewer }: TabView) {
  const { owner, pending, watching, captcha } = tab;
  return (
    <div aria-live="polite" className="shrink-0">
      {owner && (
        <div
          className={cn(
            "flex flex-wrap items-center gap-2 border-b border-line px-4 py-2 text-small-body",
            pending ? "bg-attn-tint" : "bg-sunken"
          )}
        >
          {pending ? (
            <>
              <Lock className="size-4 text-attn" />
              <span>
                Atlas needs you to sign in ·{" "}
                {captcha ? "Complete human verification" : "Verify access to staging"}
              </span>
            </>
          ) : (
            <Pill tone={watching ? "info" : "neutral"} form="plain">
              <Pill.Dot />
              {owner} {watching ? "is" : "are"} driving
            </Pill>
          )}
          {!viewer && <ControlActions tab={tab} />}
        </div>
      )}
    </div>
  );
}

function ControlActions({ tab }: { tab: Tab }) {
  const { pending, watching, setOwner } = tab;
  return pending ? (
    <>
      <Button size="sm" className="ml-auto" onClick={() => visit("login", "resolved")}>
        Done signing in
      </Button>
      <Button size="sm" variant="ghost" onClick={() => visit("login", "canceled")}>
        Cancel
      </Button>
    </>
  ) : (
    <Button
      size="sm"
      variant="secondary"
      className="ml-auto"
      onClick={() => setOwner(watching ? "You" : "")}
    >
      {watching ? "Take control" : "Release control"}
    </Button>
  );
}

function PageSurface({ tab, viewer, children }: TabView & { children: ReactNode }) {
  const { stage, reconnect, tainted, zoom, setZoom, find, query, setQuery, setFind } = tab;
  if (stage) return <BrowserStartPage {...startFixture(stage, viewer)} />;
  if (reconnect)
    return (
      <div className="m-auto">
        <Empty
          icon={WifiOff}
          title="Reconnecting to Mac Studio"
          description="CompozyOS released control when the connection closed."
          action={
            <Button variant="secondary" onClick={() => visit("tab", "remote")}>
              <Spinner />
              Retry now
            </Button>
          }
        />
      </div>
    );
  if (viewer && tainted)
    return (
      <div className="m-auto">
        <Empty
          icon={Lock}
          title="Stream paused"
          description="An operator must reload this protected tab."
        />
      </div>
    );
  return (
    <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
      {children ?? <TabPreview tab={tab} />}
      {zoom !== 100 && (
        <Button
          size="sm"
          className="absolute right-4 bottom-4"
          variant="secondary"
          onClick={() => setZoom(100)}
        >
          {zoom}% · Reset
        </Button>
      )}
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
