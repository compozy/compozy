import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { agentLabel, agentUsedTab, waitingAgents } from "../lib/browser-agent-use";
import type { BrowserTab } from "../types";
import { useBrowserLoginRequests } from "./use-browser-login-requests";
import type { BrowserWindowOptions, BrowserWindowState } from "./use-browser-window";

export type BrowserChipState = "agent" | "you" | "transfer" | "viewer";
export interface BrowserChipProps {
  state: BrowserChipState;
  /** The agent that has control, or that had it before the operator. */
  agent: string;
  /** Agents with a call that waits for control. */
  waiting?: readonly string[];
  /** The operator can scroll, find, zoom and copy while the agent has control. */
  passive?: boolean;
  /** Another person has control, so this viewer cannot take it. */
  otherPerson?: boolean;
  /** What happens during a transfer that is not a change of control. */
  detail?: string;
  pending?: boolean;
  onAction?: () => void;
}

export interface BrowserStripProps {
  /** The two states that need a decision before the page can continue. */
  state: "login" | "devtools";
  /** The agent that asks for a sign-in. */
  agent: string;
  detail?: string;
  host?: string;
  pending?: boolean;
  onAction?: () => void;
  onCancel?: () => void;
}

/** Who has control goes to the toolbar. A state that needs a decision goes above the page. */
export interface BrowserControlState {
  chip?: BrowserChipProps;
  strip?: BrowserStripProps;
}

export function useBrowserControlState(
  app: BrowserWindowOptions,
  tab: BrowserTab,
  view: BrowserWindowState,
  onTake: () => void
): BrowserControlState {
  const locale = useLocale();
  const login = useBrowserLoginRequests(
    app,
    tab.control.login_req_id && !app.readOnly ? [tab] : []
  );
  const request = login.requests[0];
  const moving = tab.state === "attaching" || tab.state === "switching";
  if (!moving && app.readOnly) {
    const otherPerson = tab.control.owner.startsWith("human:");
    return { chip: { state: "viewer", agent: view.agentName, otherPerson } };
  }
  if (!moving && request?.status === "pending") {
    const requester = (app.tabSessions ?? app.sessions)?.find(s => s.id === request.session_id);
    const resolve = (outcome: "completed" | "canceled") =>
      login.resolve.mutate(
        { tabId: tab.tab_id, requestId: request.request_id, outcome },
        { onError: error => toast.error(error.message) }
      );
    return {
      strip: {
        state: "login",
        agent:
          requester?.title ||
          agentLabel(tab, request.session_id) ||
          m.browser_agent({}, { locale }),
        host: URL.canParse(request.url) ? new URL(request.url).host : undefined,
        detail: request.reason,
        pending: login.resolve.isPending || app.stale,
        onAction: () => resolve("completed"),
        onCancel: () => resolve("canceled"),
      },
    };
  }
  return transferState(tab, view, locale) ?? driverState(tab, view, onTake);
}

function transferState(
  tab: BrowserTab,
  view: BrowserWindowState,
  locale: Locale
): BrowserControlState | undefined {
  const chip = { state: "transfer", agent: view.agentName } as const;
  if (view.profileAction.isPending && view.profileAction.variables === "clear")
    return { chip: { ...chip, detail: m.browser_clearing_browser_data({}, { locale }) } };
  if (tab.state === "attaching")
    return { chip: { ...chip, detail: m.browser_connecting({}, { locale }) } };
  if (tab.state === "switching" || view.profileAction.isPending)
    return { chip: { ...chip, detail: m.browser_moving_this_tab({}, { locale }) } };
  if (tab.control.draining || view.staleViewer) return { chip };
}

function driverState(
  tab: BrowserTab,
  view: BrowserWindowState,
  onTake: () => void
): BrowserControlState {
  const { owner, devtools } = tab.control;
  const pending = view.controlPending || view.control.isPending;
  if (devtools)
    return {
      strip: {
        state: "devtools",
        agent: view.agentName,
        pending,
        onAction: view.chrome.canUseDesktop ? () => view.chrome.more("devtools") : undefined,
      },
    };
  if (owner.startsWith("agent:"))
    return {
      chip: {
        state: "agent",
        agent: agentLabel(tab, owner.slice("agent:".length)) || view.agentName,
        passive: view.passive.active,
        pending,
        onAction: onTake,
      },
    };
  if (view.driving && (view.pausedAgent || agentUsedTab(tab)))
    return {
      chip: {
        state: "you",
        agent: view.pausedAgent ?? view.agentName,
        waiting: waitingAgents(tab, view.agentName),
        pending,
        onAction: () => view.control.mutate("release"),
      },
    };
  if (!view.driving && owner !== "unclaimed")
    return { chip: { state: "viewer", agent: view.agentName, otherPerson: true } };
  return {};
}
