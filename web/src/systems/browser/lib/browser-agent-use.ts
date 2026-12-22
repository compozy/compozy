import type { BrowserTab } from "../types";

/** The name that the tab snapshot gives to a session that uses it. */
export function agentLabel(tab: BrowserTab, sessionId: string) {
  // A remote computer with an older daemon does not send `use`.
  const { acting = [], waiting = [] } = tab.use ?? {};
  return [...acting, ...waiting].find(agent => agent.session_id === sessionId)?.label;
}

/** Agents with a call that waits for control. `fallback` names an agent without a label. */
export function waitingAgents(tab: BrowserTab, fallback: string) {
  return (tab.use?.waiting ?? []).map(agent => agent.label || fallback);
}

/** True when an agent opened the tab or works on it. */
export function agentUsedTab(tab: BrowserTab) {
  return Boolean(tab.group?.key.startsWith("agent:") || tab.use?.waiting?.length);
}
