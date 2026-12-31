import type {
  ProviderProxyPatch,
  ProviderProxyProviderStatus,
  ProviderProxyStatus,
  ProviderUsageEnvelope,
  ProviderUsageError,
  ProviderUsagePoolAccount,
  ProviderUsageTarget,
} from "../types";

import {
  PROVIDER_USAGE_FIXTURE_NOW,
  balanceTarget,
  claudeAliasTarget,
  usageEnvelope,
  usageTarget,
  usageWindow,
} from "./fixtures";

// Providers that use the provider proxy. Every name, address and number here is invented.

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

function at(now: number, offsetMs: number): string {
  return new Date(now + offsetMs).toISOString();
}

export function poolAccount(
  overrides: Partial<ProviderUsagePoolAccount> & Pick<ProviderUsagePoolAccount, "id" | "label">
): ProviderUsagePoolAccount {
  return {
    plan: "",
    state: "available",
    available_at: null,
    windows: [],
    balances: [],
    spend_caps: [],
    measured_at: null,
    error: null,
    ...overrides,
  };
}

/** The two limits of an account, in percent used, with the time to their resets. */
export function accountWindows(
  now: number,
  { session, weekly }: { session: number; weekly: number },
  resets: { session: number; weekly: number } = { session: 2 * HOUR, weekly: 3 * DAY }
) {
  return [
    usageWindow({
      id: "session",
      label: "Session",
      kind: "session",
      duration_seconds: 18_000,
      used_percent: session,
      resets_at: at(now, resets.session),
    }),
    usageWindow({
      id: "weekly",
      label: "Weekly",
      kind: "weekly",
      duration_seconds: 604_800,
      used_percent: weekly,
      resets_at: at(now, resets.weekly),
    }),
  ];
}

/** A provider that uses the proxy. The daemon counts its accounts and gives one window for them. */
export function pooledTarget(
  overrides: Partial<ProviderUsageTarget> &
    Pick<ProviderUsageTarget, "provider_id" | "provider_name" | "pool" | "accounts">,
  now = PROVIDER_USAGE_FIXTURE_NOW
): ProviderUsageTarget {
  const available = overrides.pool?.accounts_available ?? 0;
  const total = overrides.pool?.accounts_total ?? 0;
  return usageTarget({
    source: { kind: "provider_proxy", label: "Provider proxy" },
    windows: [
      usageWindow({
        id: "pool",
        label: `${available} of ${total} available`,
        used_percent: total > 0 ? ((total - available) / total) * 100 : null,
      }),
    ],
    measured_at: at(now, -2 * MINUTE),
    checked_at: at(now, -2 * MINUTE),
    ...overrides,
  });
}

/** Six Claude accounts, one in each state that an account can have. */
export function claudePoolTarget(now = PROVIDER_USAGE_FIXTURE_NOW): ProviderUsageTarget {
  return pooledTarget(
    {
      provider_id: "claude",
      provider_name: "Claude",
      pool: { state: "open", accounts_total: 4, accounts_available: 3, reopens_at: null },
      accounts: [
        poolAccount({
          id: "acc_mira",
          label: "mira@studio.example",
          plan: "max_20x",
          windows: [
            ...accountWindows(now, { session: 34, weekly: 61 }),
            usageWindow({
              id: "weekly_opus",
              label: "Weekly · Opus",
              kind: "model",
              duration_seconds: 604_800,
              used_percent: 92,
              resets_at: at(now, 3 * DAY),
            }),
          ],
          spend_caps: [
            {
              id: "extra_usage",
              label: "Extra usage",
              used: { value: "12.40", unit: "USD" },
              limit: { value: "50.00", unit: "USD" },
              used_percent: 24.8,
              resets_at: null,
              enabled: true,
            },
          ],
          measured_at: at(now, -2 * MINUTE),
        }),
        poolAccount({
          id: "acc_noor",
          label: "noor@studio.example",
          plan: "pro",
          windows: accountWindows(
            now,
            { session: 6, weekly: 99.6 },
            { session: HOUR, weekly: DAY }
          ),
          measured_at: at(now, -3 * MINUTE),
        }),
        poolAccount({
          id: "acc_theo",
          label: "theo@studio.example",
          plan: "max_5x",
          state: "waiting",
          available_at: at(now, 41 * MINUTE),
          windows: accountWindows(
            now,
            { session: 100, weekly: 48 },
            { session: 41 * MINUTE, weekly: 2 * DAY }
          ),
          measured_at: at(now, -2 * MINUTE),
        }),
        poolAccount({
          id: "acc_ines",
          label: "ines@studio.example",
          plan: "pro",
          windows: accountWindows(now, { session: 52, weekly: 30 }),
          measured_at: at(now, -48 * MINUTE),
          error: {
            code: "provider_unavailable",
            message: "Claude did not answer the usage request",
            action: "retry",
            retry_after: null,
          },
        }),
        poolAccount({ id: "acc_omar", label: "omar@studio.example", state: "needs_sign_in" }),
        poolAccount({ id: "acc_lena", label: "lena@studio.example", state: "off" }),
      ],
    },
    now
  );
}

/** Two Codex accounts at their limit: nothing is available until the first one returns. */
export function codexPoolTarget(now = PROVIDER_USAGE_FIXTURE_NOW): ProviderUsageTarget {
  return pooledTarget(
    {
      provider_id: "codex",
      provider_name: "Codex",
      pool: {
        state: "waiting",
        accounts_total: 2,
        accounts_available: 0,
        reopens_at: at(now, 73 * MINUTE),
      },
      accounts: [
        poolAccount({
          id: "acc_ravi",
          label: "ravi@studio.example",
          plan: "pro",
          state: "waiting",
          available_at: at(now, 73 * MINUTE),
          windows: accountWindows(
            now,
            { session: 100, weekly: 72 },
            { session: 73 * MINUTE, weekly: 4 * DAY }
          ),
          measured_at: at(now, -MINUTE),
        }),
        poolAccount({
          id: "acc_june",
          label: "june@studio.example",
          plan: "plus",
          state: "waiting",
          windows: [
            usageWindow({
              id: "session",
              label: "Session",
              kind: "session",
              duration_seconds: 18_000,
              used_percent: 100,
            }),
          ],
          measured_at: at(now, -MINUTE),
        }),
      ],
    },
    now
  );
}

type HiddenProxy = "no-key" | "key-refused" | "client-key-refused" | "update-required";
type ProxyFailure = "checking" | "offline" | HiddenProxy;

/** What the daemon says to every provider of a proxy that it cannot read. */
const PROXY_FAILURES: Record<
  ProxyFailure,
  Pick<ProviderUsageError, "code" | "message" | "action">
> = {
  checking: {
    code: "provider_proxy_checking",
    message: "CompozyOS is checking the provider proxy.",
    action: "retry",
  },
  offline: {
    code: "provider_proxy_unreachable",
    message: "The provider proxy at http://127.0.0.1:8317 does not answer.",
    action: "retry",
  },
  "no-key": {
    code: "provider_proxy_management_key_missing",
    message: "Add the management key to read account usage.",
    action: "configure",
  },
  "key-refused": {
    code: "provider_proxy_management_key_refused",
    message:
      "The provider proxy refused the management key. CompozyOS will not try again until you change it.",
    action: "configure",
  },
  "client-key-refused": {
    code: "provider_proxy_client_key_refused",
    message: "The provider proxy refused the client key.",
    action: "configure",
  },
  "update-required": {
    code: "provider_proxy_update_required",
    message: "This CLIProxyAPI version has no v8 management API.",
    action: "configure",
  },
};

export function proxyError(kind: ProxyFailure): ProviderUsageError {
  return { ...PROXY_FAILURES[kind], retry_after: null };
}

/** The proxy stopped answering: the daemon keeps the last accounts and says why they are old. */
export function offlinePool(
  target: ProviderUsageTarget,
  kind: "checking" | "offline" = "offline"
): ProviderUsageTarget {
  return { ...target, status: "stale", error: proxyError(kind) };
}

/** A provider of a proxy that was never read. */
export function unreadPool(target: ProviderUsageTarget, kind: ProxyFailure): ProviderUsageTarget {
  return {
    ...target,
    status: "error",
    error: proxyError(kind),
    pool: { state: "unknown", accounts_total: 0, accounts_available: 0, reopens_at: null },
    accounts: [],
    windows: [],
    measured_at: null,
  };
}

/** Every provider uses the proxy. */
export function pooledUsageEnvelope(
  overrides: Partial<ProviderUsageEnvelope> = {},
  now = PROVIDER_USAGE_FIXTURE_NOW
): ProviderUsageEnvelope {
  return usageEnvelope([claudePoolTarget(now), codexPoolTarget(now)], overrides, now);
}

/** A second Claude login and a provider that sells credit keep their own sign-in. */
export function mixedUsageTargets(now = PROVIDER_USAGE_FIXTURE_NOW): ProviderUsageTarget[] {
  return [claudePoolTarget(now), claudeAliasTarget(now), codexPoolTarget(now), balanceTarget(now)];
}

export function mixedUsageEnvelope(now = PROVIDER_USAGE_FIXTURE_NOW): ProviderUsageEnvelope {
  return usageEnvelope(mixedUsageTargets(now), {}, now);
}

/** The proxy does not answer, and the direct sign-ins still do. */
export function offlineUsageEnvelope(now = PROVIDER_USAGE_FIXTURE_NOW): ProviderUsageEnvelope {
  return silentUsageEnvelope("offline", now);
}

/** The daemon has no answer from the proxy yet, and keeps the last accounts. */
export function checkingUsageEnvelope(now = PROVIDER_USAGE_FIXTURE_NOW): ProviderUsageEnvelope {
  return silentUsageEnvelope("checking", now);
}

function silentUsageEnvelope(kind: "checking" | "offline", now: number): ProviderUsageEnvelope {
  const targets = mixedUsageTargets(now).map(target =>
    target.pool ? offlinePool(target, kind) : target
  );
  return usageEnvelope(targets, {}, now);
}

/** Sessions use the proxy, but CompozyOS cannot read its accounts. */
export function hiddenUsageEnvelope(
  kind: HiddenProxy = "no-key",
  now = PROVIDER_USAGE_FIXTURE_NOW
): ProviderUsageEnvelope {
  const targets = mixedUsageTargets(now).map(target =>
    target.pool ? unreadPool(target, kind) : target
  );
  return usageEnvelope(targets, {}, now);
}

export function proxyStatus(overrides: Partial<ProviderProxyStatus> = {}): ProviderProxyStatus {
  return {
    base_url: "http://127.0.0.1:8317",
    checked_at: null,
    enabled: true,
    error: null,
    has_client_key: true,
    has_management_key: true,
    kind: "cliproxyapi",
    providers: [],
    recheck: { available: true, enabled: true },
    resume_sessions: true,
    state: "connected",
    version: "8.1.36",
    warnings: [],
    ...overrides,
  };
}

/** What the daemon says of the proxy itself while it cannot use it. */
export function proxyProblem(
  state: "unreachable" | "management_key_refused" | "client_key_refused" | "update_required",
  message: string
): Partial<ProviderProxyStatus> {
  return { state, error: { code: `provider_proxy_${state}`, message, action: "" } };
}

/** No address is saved: each provider uses its own sign-in. */
export function disconnectedProxyStatus(): ProviderProxyStatus {
  return proxyStatus({
    base_url: undefined,
    enabled: false,
    has_client_key: false,
    has_management_key: false,
    state: "off",
    version: "",
  });
}

export function proxyProvider(
  provider_id: string,
  overrides: Partial<ProviderProxyProviderStatus> = {}
): ProviderProxyProviderStatus {
  return {
    provider_id,
    route: "automatic",
    active_route: "proxy",
    command_override: false,
    pool: { state: "open", accounts_total: 5, accounts_available: 3, reopens_at: null },
    ...overrides,
  };
}

/** Claude has accounts, Codex waits for one, and Antigravity stays on its custom command. */
export function connectedProxyStatus(
  overrides: Partial<ProviderProxyStatus> = {},
  now = Date.now()
): ProviderProxyStatus {
  return proxyStatus({
    checked_at: at(now, -2 * MINUTE),
    providers: [
      proxyProvider("claude"),
      proxyProvider("codex", {
        command_override: true,
        pool: {
          state: "waiting",
          accounts_total: 2,
          accounts_available: 0,
          reopens_at: at(now, 73 * MINUTE),
        },
      }),
      proxyProvider("agy", {
        active_route: "custom_command",
        command_override: true,
        pool: { state: "open", accounts_total: 1, accounts_available: 1, reopens_at: null },
      }),
    ],
    ...overrides,
  });
}

/** The proxy with an unknown count of accounts for each provider, as without a management key. */
export function hiddenProxyStatus(
  overrides: Partial<ProviderProxyStatus> = {}
): ProviderProxyStatus {
  const status = connectedProxyStatus(overrides);
  return {
    ...status,
    providers: status.providers.map(provider => ({
      ...provider,
      pool: { state: "unknown", accounts_total: 0, accounts_available: 0, reopens_at: null },
    })),
  };
}

/** What the daemon keeps after a change that it accepts. */
export function changedProxyStatus(
  status: ProviderProxyStatus,
  { enabled, providers = {}, recheck_accounts, resume_sessions }: ProviderProxyPatch
): ProviderProxyStatus {
  const on = enabled ?? status.enabled;
  return {
    ...status,
    enabled: on,
    state: on === status.enabled ? status.state : on ? "connected" : "off",
    recheck: { ...status.recheck, enabled: recheck_accounts ?? status.recheck.enabled },
    resume_sessions: resume_sessions ?? status.resume_sessions,
    providers: status.providers.map(provider => {
      const route = providers[provider.provider_id] === "direct" ? "direct" : "automatic";
      const next = provider.provider_id in providers ? route : provider.route;
      const routed = on && next === "automatic" ? "proxy" : "direct";
      return {
        ...provider,
        route: next,
        active_route: provider.active_route === "custom_command" ? "custom_command" : routed,
      };
    }),
  };
}
