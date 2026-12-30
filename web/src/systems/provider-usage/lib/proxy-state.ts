import type { ProviderUsageTarget } from "../types";

import type { ProviderUsageProxyModel, ProviderUsageViewModel } from "./view-model";

type ProxyState = ProviderUsageProxyModel["state"];

const PROXY_CODE_PREFIX = "provider_proxy_";
const MANAGEMENT_KEY_MISSING = "provider_proxy_management_key_missing";

/** The codes that say something else than "its accounts cannot be read". */
const SILENT_STATES: Readonly<Record<string, ProxyState>> = {
  provider_proxy_checking: "checking",
  provider_proxy_unreachable: "offline",
};

function targetState({ error }: ProviderUsageTarget): ProxyState {
  if (!error?.code.startsWith(PROXY_CODE_PREFIX)) return "connected";
  return SILENT_STATES[error.code] ?? "hidden";
}

/** The strongest claim first: two providers can be from before and after one change. */
const STATE_ORDER: readonly ProxyState[] = ["hidden", "offline", "checking"];

/**
 * The state of the proxy behind these providers. The daemon gives every provider the code of the
 * proxy that it cannot read, so a client without access to the settings knows it too.
 */
export function proxyStateOf(targets: readonly ProviderUsageTarget[]): ProxyState {
  const states = targets.map(targetState);
  return STATE_ORDER.find(state => states.includes(state)) ?? "connected";
}

/** Why the accounts are hidden, as the daemon says it. */
export function hiddenReasonOf(
  targets: readonly ProviderUsageTarget[]
): ProviderUsageProxyModel["reason"] {
  return targets.find(target => targetState(target) === "hidden")?.error ?? null;
}

/** The view while an operator check runs: the last answer is not the answer of that check. */
export function withProxyCheck(
  viewModel: ProviderUsageViewModel,
  checking: boolean
): ProviderUsageViewModel {
  const { proxy } = viewModel;
  if (!checking || proxy?.state !== "offline") return viewModel;
  return { ...viewModel, proxy: { ...proxy, state: "checking" } };
}

/** The proxy gives no news now: its numbers are the last known ones, and it cannot read others. */
export function isProxySilent(proxy: ProviderUsageProxyModel | null): boolean {
  return proxy?.state === "offline" || proxy?.state === "checking";
}

/** The proxy works, and its management key is the one thing that is missing to see the accounts. */
export function needsManagementKey(proxy: ProviderUsageProxyModel | null): boolean {
  return proxy?.state === "hidden" && proxy.reason?.code === MANAGEMENT_KEY_MISSING;
}
