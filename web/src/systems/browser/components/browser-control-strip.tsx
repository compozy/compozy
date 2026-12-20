import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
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
  const locale = useLocale();

  if (state === "idle") return null;
  const text = {
    dormant: m.browser_dormant({}, { locale }),
    agent: m.browser_agent_is_driving({ agent }, { locale }),
    paused: m.browser_you_are_driving_agent_is_paused({ agent }, { locale }),
    login: host
      ? m.browser_agent_needs_you_to_sign_in_to_host({ agent, host }, { locale })
      : m.browser_agent_needs_you_to_sign_in({ agent }, { locale }),
    devtools: m.browser_devtools_is_open_agents_are_paused({}, { locale }),
    transfer: detail ?? m.browser_transferring_control({}, { locale }),
    viewer: m.browser_view_only({}, { locale }),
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
  const locale = useLocale();

  if (state === "idle") return null;
  const action = {
    dormant: "",
    agent: m.browser_take_control({}, { locale }),
    paused: m.browser_hand_back({}, { locale }),
    login: m.browser_done_signing_in({}, { locale }),
    devtools: m.browser_close_devtools({}, { locale }),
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
          {m.browser_cancel({}, { locale })}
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
  const locale = useLocale();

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
        agent={requester?.title ?? m.browser_agent({}, { locale })}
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
  const locale = useLocale();

  if (tab.state === "switching" || tab.state === "attaching" || view.profileAction.isPending)
    return (
      <BrowserControlStrip
        state="transfer"
        agent={view.agentName}
        detail={
          view.profileAction.variables === "clear"
            ? m.browser_clearing_browser_data({}, { locale })
            : tab.state === "attaching"
              ? m.browser_connecting({}, { locale })
              : m.browser_moving_this_tab({}, { locale })
        }
      />
    );
  if (tab.control.draining || view.staleViewer)
    return <BrowserControlStrip state="transfer" agent={view.agentName} />;
  return <DriverActions tab={tab} view={view} onTake={onTake} />;
}

function DriverActions({ tab, view, onTake }: DriverProps) {
  const locale = useLocale();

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
        detail={view.chrome.loading ? m.browser_loading_the_page({}, { locale }) : undefined}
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
        detail={m.browser_another_person_is_driving({}, { locale })}
      />
    );
  return null;
}
