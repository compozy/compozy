import type {
  ProviderProxyConnectRequest,
  ProviderProxyPatch,
  ProviderProxyProviderStatus,
  ProviderProxyStatus,
} from "@/systems/provider-usage";

import type { SettingsProviderEntry } from "../types";

/** Where the keys go: `private` is cleartext on a network that other devices can read. */
export type ProviderProxyAddressKind = "empty" | "invalid" | "secure" | "local" | "private";

const MAX_ADDRESS_LENGTH = 2048;

function ipv4Kind(host: string): "local" | "private" | null {
  const parts = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host)?.slice(1).map(Number);
  if (!parts) return null;
  const [first = 0, second = 0] = parts;
  if (first === 127) return "local";
  if (first === 10 || (first === 192 && second === 168)) return "private";
  return first === 172 && second >= 16 && second <= 31 ? "private" : null;
}

/** The URL parser writes an IPv4-mapped address as two groups: `::ffff:7f00:1`. */
function mappedIPv4(host: string): string | null {
  const groups = /^::ffff:([0-9a-f]{1,4}):([0-9a-f]{1,4})$/.exec(host);
  if (!groups) return null;
  const high = Number.parseInt(groups[1] ?? "", 16);
  const low = Number.parseInt(groups[2] ?? "", 16);
  return [high >> 8, high & 255, low >> 8, low & 255].join(".");
}

function cleartextHostKind(hostname: string): "local" | "private" | null {
  if (hostname === "localhost") return "local";
  if (!hostname.startsWith("[")) return ipv4Kind(hostname);
  const host = hostname.slice(1, -1);
  if (host === "::1") return "local";
  const mapped = mappedIPv4(host);
  if (mapped !== null) return ipv4Kind(mapped);
  return /^f[cd][0-9a-f]{2}:/.test(host) ? "private" : null;
}

/** The address as the daemon accepts it: an origin without the slash that a browser copies. */
export function normalizeProviderProxyAddress(raw: string): string {
  return raw.trim().replace(/\/$/, "");
}

/**
 * Classifies an address before a key leaves this form. It follows the rule of the daemon
 * (`ProviderProxyOrigin`): https, or http to this computer or to a literal private address.
 */
export function providerProxyAddressKind(raw: string): ProviderProxyAddressKind {
  const address = normalizeProviderProxyAddress(raw);
  if (address === "") return "empty";
  if (address.length > MAX_ADDRESS_LENGTH || !URL.canParse(address)) return "invalid";
  // An origin only: a path, a query, a fragment or a credential is refused.
  if (!/^https?:\/\/[^/?#@%\\\s]+$/.test(address)) return "invalid";
  const { protocol, hostname } = new URL(address);
  if (protocol === "https:") return "secure";
  // `URL` lowercases a name and expands a short IPv4 form. The daemon reads the typed text and
  // refuses both.
  const typedHost = address.slice("http://".length).replace(/:\d*$/, "");
  if (!hostname.startsWith("[") && typedHost !== hostname) return "invalid";
  return cleartextHostKind(hostname) ?? "invalid";
}

/** An address is saved, although the switch can be off. */
export function isProviderProxySaved(status: ProviderProxyStatus): boolean {
  return Boolean(status.base_url);
}

export function isProviderProxyCleartext(status: ProviderProxyStatus): boolean {
  return (
    status.warnings.includes("private_http") ||
    providerProxyAddressKind(status.base_url ?? "") === "private"
  );
}

/** The daemon refuses a route for a provider with its own API key. */
export function usesOwnProviderKey(entry: SettingsProviderEntry | undefined): boolean {
  return entry?.settings.auth_mode?.trim() === "bound_secret";
}

/**
 * One provider got accounts after the connection, or it is an exception. Its sessions change only
 * when the operator asks.
 */
export function canUseProviderProxy(
  status: ProviderProxyStatus,
  provider: ProviderProxyProviderStatus,
  entry: SettingsProviderEntry | undefined
): boolean {
  return (
    status.enabled &&
    provider.route === "direct" &&
    provider.pool.accounts_total > 0 &&
    !usesOwnProviderKey(entry)
  );
}

export type ProviderProxyRoutes = Record<string, "automatic" | "direct">;

export function savedProviderProxyRoutes(status: ProviderProxyStatus): ProviderProxyRoutes {
  return Object.fromEntries(status.providers.map(({ provider_id, route }) => [provider_id, route]));
}

/** The form of the dialog. Its keys exist only here and in the request. */
export interface ProviderProxyDraft {
  address: string;
  clientKey: string;
  managementKey: string;
  /** Only the routes that the operator changed. The others follow the saved state. */
  routes: ProviderProxyRoutes;
}

export function providerProxyDraft(status: ProviderProxyStatus): ProviderProxyDraft {
  return {
    address: status.base_url ?? "",
    clientKey: "",
    managementKey: "",
    routes: {},
  };
}

export type ProviderProxyChange =
  | { kind: "connect"; body: ProviderProxyConnectRequest }
  | { kind: "update"; body: ProviderProxyPatch };

/**
 * What the dialog sends, or null while it cannot send. A new address or key goes through the
 * connection test. A change of the exceptions alone does not contact the proxy with a new key.
 */
export function providerProxyChange(
  draft: ProviderProxyDraft,
  status: ProviderProxyStatus
): ProviderProxyChange | null {
  const kind = providerProxyAddressKind(draft.address);
  if (kind === "empty" || kind === "invalid") return null;
  const address = normalizeProviderProxyAddress(draft.address);
  const clientKey = draft.clientKey.trim();
  const managementKey = draft.managementKey.trim();
  // The dialog shows the cleartext warning for this kind of address, above its save button. The
  // daemon sends no key to such an address without this confirmation.
  const acknowledged = kind === "private" ? { acknowledge_private_http: true } : {};
  const keys = {
    ...(clientKey ? { client_key: clientKey } : {}),
    ...(managementKey ? { management_key: managementKey } : {}),
  };
  // Without a client key, saved or typed, the daemon cannot test the connection.
  if (!clientKey && !status.has_client_key) return null;
  if (!isProviderProxySaved(status)) {
    return { kind: "connect", body: { base_url: address, ...acknowledged, ...keys } };
  }
  const saved = savedProviderProxyRoutes(status);
  if (address !== status.base_url || clientKey || managementKey) {
    const providers = { ...saved, ...draft.routes };
    return {
      kind: "connect",
      // Each route goes with the change, so a new key never moves a provider by itself. A saved key
      // that the operator did not type again stays in the Vault.
      body: { base_url: address, keys_from_vault: true, providers, ...acknowledged, ...keys },
    };
  }
  const changed = Object.entries(draft.routes).filter(([id, route]) => saved[id] !== route);
  return changed.length > 0
    ? { kind: "update", body: { providers: Object.fromEntries(changed) } }
    : null;
}
