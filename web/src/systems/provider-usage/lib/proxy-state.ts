import type { ProviderProxyStatus } from "../types";

import type { ProviderUsageProxyModel, ProviderUsageViewModel } from "./view-model";

/** What this client knows about the proxy itself, apart from the usage of its accounts. */
export interface ProviderProxyReading {
  /** `null` while the daemon gave no state, or this client cannot read it. */
  status: ProviderProxyStatus | null;
  /** The state is on its way. */
  reading: boolean;
  /** The operator asked the daemon to contact the proxy, and it did not answer yet. */
  checking: boolean;
}

/**
 * The usage read has one code for a proxy that does not answer and for one that the daemon did not
 * contact yet. Only the proxy's own state tells them apart, so nothing is called offline before it
 * says so. Without that state the usage read is all there is.
 */
function proxyState(
  usage: ProviderUsageProxyModel["state"],
  { status, reading, checking }: ProviderProxyReading
): ProviderUsageProxyModel["state"] {
  const unreachable = status?.state === "unreachable";
  if (usage === "connected" || (usage === "hidden" && !unreachable)) return usage;
  if (checking) return "checking";
  if (status) return unreachable ? "offline" : "checking";
  return reading ? "checking" : "offline";
}

/** The view with the state of the proxy itself, and the daemon's code for what is wrong with it. */
export function withProxyStatus(
  viewModel: ProviderUsageViewModel,
  proxyReading: ProviderProxyReading
): ProviderUsageViewModel {
  const { proxy } = viewModel;
  if (!proxy) return viewModel;
  const state = proxyState(proxy.state, proxyReading);
  const problem = proxyReading.status?.error;
  const reason = problem ? { code: problem.code, message: problem.message.trim() } : proxy.reason;
  return {
    ...viewModel,
    proxy: { ...proxy, state, reason: state === "hidden" ? reason : null },
  };
}

/** The proxy gives no news now: its numbers are the last known ones, and it cannot read others. */
export function isProxySilent(proxy: ProviderUsageProxyModel | null): boolean {
  return proxy?.state === "offline" || proxy?.state === "checking";
}

/** The management key is the one thing that is missing to see the accounts. */
export function needsManagementKey(
  proxy: ProviderUsageProxyModel | null,
  hasManagementKey: boolean | null | undefined
): boolean {
  return proxy?.state === "hidden" && hasManagementKey === false && !proxy.reason?.code;
}
