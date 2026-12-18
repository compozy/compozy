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
  cn,
  useTopbarSlot,
} from "@compozy/ui";
import { Globe, Lock, MousePointerClick, ShieldCheck, WifiOff } from "@compozy/ui/icons";
import { useBrowserTab, type TabScene } from "./hooks/use-browser-tab";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { TabDrawer } from "./journal";
import { Desk } from "./desk";
import { StorePage } from "./checkout";
import { BrowserChromeRow, FindBar } from "./chrome";
import { visit } from "./navigation";
import { BrowserStart } from "./start";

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
  const {
    url,
    stage,
    owner,
    setOwner,
    zoom,
    setZoom,
    appearance,
    setAppearance,
    drawer,
    setDrawer,
    dialog,
    setDialog,
    desktop,
    setDesktop,
    devtools,
    setDevtools,
    find,
    setFind,
    query,
    setQuery,
    pending,
    tainted,
    remote,
    reconnect,
    watching,
    locked,
    loading,
    active,
    profile,
    more,
    navigate,
    back,
    forward,
    reload,
    captcha,
  } = useBrowserTab({ state, viewer, mode, initialAddress });
  useTopbarSlot({
    status: (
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
    ),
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
            {!viewer &&
              (pending ? (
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
              ))}
          </div>
        )}
      </div>
      <TabDrawer state={state} viewer={viewer} open={drawer} close={() => setDrawer(false)}>
        {stage ? (
          <BrowserStart state={stage} viewer={viewer} />
        ) : reconnect ? (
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
        ) : viewer && tainted ? (
          <div className="m-auto">
            <Empty
              icon={Lock}
              title="Stream paused"
              description="An operator must reload this protected tab."
            />
          </div>
        ) : (
          <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
            {children ?? (
              <div
                className="min-h-0 flex-1 overflow-auto"
                data-surface={desktop ? "desktop" : "headless"}
              >
                <div
                  className={cn("min-h-full bg-canvas", appearance.toLowerCase())}
                  data-theme={appearance === "System" ? undefined : appearance.toLowerCase()}
                  style={{ zoom: zoom / 100 }}
                >
                  <StorePage
                    key={url}
                    url={url}
                    disabled={locked}
                    cursor={owner === "Atlas" && <Cursor />}
                  />
                </div>
              </div>
            )}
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
        )}
      </TabDrawer>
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
    </>
  );
}
