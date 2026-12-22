import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { useBrowserLoginRequests } from "../hooks/use-browser-login-requests";
import type { BrowserWindowOptions, BrowserWindowState } from "../hooks/use-browser-window";
import { agentLabel, agentUsedTab, waitingAgents } from "../lib/browser-agent-use";
import type { BrowserTab } from "../types";
import { BrowserControlStrip } from "./browser-control-strip";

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
        agent={
          requester?.title || agentLabel(tab, request.session_id) || m.browser_agent({}, { locale })
        }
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
        agent={agentLabel(tab, tab.control.owner.slice("agent:".length)) || view.agentName}
        passive={view.passive.active}
        detail={view.chrome.loading ? m.browser_loading_the_page({}, { locale }) : undefined}
        pending={pending}
        onAction={onTake}
      />
    );
  if (view.driving && (view.pausedAgent || agentUsedTab(tab)))
    return (
      <BrowserControlStrip
        state="you"
        agent={view.pausedAgent ?? view.agentName}
        waiting={waitingAgents(tab, view.agentName)}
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
