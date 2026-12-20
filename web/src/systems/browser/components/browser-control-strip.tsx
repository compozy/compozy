import { useBrowserLoginRequests } from "../hooks/use-browser-login-requests";
import type { BrowserWindowOptions, BrowserWindowState } from "../hooks/use-browser-window";
import type { BrowserTab } from "../types";
import { Button, cn, toast } from "@compozy/ui";
import { Lock, MousePointerClick } from "@compozy/ui/icons";

export type BrowserStripState =
  | "idle"
  | "dormant"
  | "agent"
  | "paused"
  | "login"
  | "devtools"
  | "transfer"
  | "viewer";
export interface BrowserStripProps {
  state: BrowserStripState;
  agent: string;
  detail?: string;
  host?: string;
  pending?: boolean;
  onAction?: () => void;
  onCancel?: () => void;
}
export function BrowserControlStrip({
  state,
  agent,
  detail,
  host,
  pending,
  onAction,
  onCancel,
}: BrowserStripProps) {
  if (state === "idle") return null;
  const text = {
    dormant: "Dormant",
    agent: agent + " is driving",
    paused: "You are driving. " + agent + " is paused.",
    login: agent + " needs you to sign in" + (host ? " to " + host : ""),
    devtools: "DevTools is open. Agents are paused.",
    transfer: detail ?? "Transferring control…",
    viewer: "View only",
  }[state];
  return (
    <div
      className={cn(
        "flex shrink-0 flex-wrap items-center gap-2 border-b border-line px-3 py-1.5 text-small-body",
        state === "agent" ? "bg-info-tint" : state === "login" ? "bg-attn-tint" : "bg-sunken",
        state === "dormant" && "text-muted-foreground"
      )}
    >
      {state === "login" && <Lock className="size-4 text-attn" />}
      {state === "agent" && <MousePointerClick className="size-4 text-info" />}
      <span role="status" className="min-w-0 flex-1 wrap-anywhere">
        <span className="font-medium">{text}</span>
        {state !== "transfer" && detail && (
          <span className="text-muted-foreground"> · {detail}</span>
        )}
      </span>
      <StripActions state={state} pending={pending} onAction={onAction} onCancel={onCancel} />
    </div>
  );
}

function StripActions({ state, pending, onAction, onCancel }: Omit<BrowserStripProps, "agent">) {
  if (state === "idle") return null;
  const action = {
    dormant: "",
    agent: "Take control",
    paused: "Hand back",
    login: "Done signing in",
    devtools: "Close DevTools",
    transfer: "",
    viewer: "",
  }[state];
  return (
    <>
      {action && onAction && (
        <Button
          size="sm"
          variant={state === "login" ? "primary" : "secondary"}
          disabled={pending}
          onClick={onAction}
        >
          {action}
        </Button>
      )}
      {state === "login" && onCancel && (
        <Button variant="ghost" size="sm" disabled={pending} onClick={onCancel}>
          Cancel
        </Button>
      )}
    </>
  );
}

type ControlProps = {
  app: BrowserWindowOptions;
  tab: BrowserTab;
  view: BrowserWindowState;
  onTake: () => void;
};
export function BrowserControlBanner({ app, tab, view, onTake }: ControlProps) {
  const login = useBrowserLoginRequests(
    app,
    tab.control.login_req_id && !app.readOnly ? [tab] : []
  );
  const request = login.requests[0];

  if (tab.state === "attaching" || tab.state === "switching")
    return <DriverBanner view={view} tab={tab} onTake={onTake} />;
  if (app.readOnly) return <BrowserControlStrip state="viewer" agent={view.agentName} />;
  if (request?.status === "pending") {
    const requester = (app.tabSessions ?? app.sessions)?.find(s => s.id === request.session_id);
    const resolve = (outcome: "completed" | "canceled") =>
      login.resolve.mutate(
        { tabId: tab.tab_id, requestId: request.request_id, outcome },
        { onError: error => toast.error(error.message) }
      );
    return (
      <BrowserControlStrip
        state="login"
        agent={requester?.title ?? "Agent"}
        host={URL.canParse(request.url) ? new URL(request.url).host : undefined}
        detail={request.reason}
        pending={login.resolve.isPending || app.stale}
        onAction={() => resolve("completed")}
        onCancel={() => resolve("canceled")}
      />
    );
  }
  return <DriverBanner view={view} tab={tab} onTake={onTake} />;
}
type DriverProps = Omit<ControlProps, "app">;

function DriverBanner({ tab, view, onTake }: DriverProps) {
  if (tab.state === "switching" || tab.state === "attaching" || view.profileAction.isPending)
    return (
      <BrowserControlStrip
        state="transfer"
        agent={view.agentName}
        detail={
          view.profileAction.variables === "clear"
            ? "Clearing browser data…"
            : tab.state === "attaching"
              ? "Connecting…"
              : "Moving this tab…"
        }
      />
    );
  if (tab.control.draining || view.staleViewer)
    return <BrowserControlStrip state="transfer" agent={view.agentName} />;
  return <DriverActions tab={tab} view={view} onTake={onTake} />;
}

function DriverActions({ tab, view, onTake }: DriverProps) {
  const pending = view.controlPending || view.control.isPending;
  if (tab.control.devtools)
    return (
      <BrowserControlStrip
        state="devtools"
        agent={view.agentName}
        pending={pending}
        onAction={view.chrome.canUseDesktop ? () => view.chrome.more("devtools") : undefined}
      />
    );
  if (tab.control.owner.startsWith("agent:"))
    return (
      <BrowserControlStrip
        state="agent"
        agent={view.agentName}
        detail={view.chrome.loading ? "Loading the page" : undefined}
        pending={pending}
        onAction={onTake}
      />
    );
  if (view.pausedAgent)
    return (
      <BrowserControlStrip
        state="paused"
        agent={view.pausedAgent}
        pending={pending}
        onAction={() => view.control.mutate("release")}
      />
    );
  if (!view.driving && tab.control.owner !== "unclaimed")
    return (
      <BrowserControlStrip
        state="viewer"
        agent={view.agentName}
        detail="Another person is driving."
      />
    );
  return null;
}
