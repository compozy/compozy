import { lookup } from "node:dns/promises";
import { isIP } from "node:net";

export interface NavigationPolicy {
  policy_version: number;
  has_required_pre_navigate_hook: boolean;
  chain_timeout_ms: number;
}

function host(url: URL): string {
  return url.hostname.replace(/^\[|\]$|\.+$/gu, "");
}

function local(name: string): boolean {
  return (
    name === "localhost" ||
    name.endsWith(".localhost") ||
    name === "::1" ||
    name === "::" ||
    name === "0.0.0.0" ||
    name.startsWith("127.") ||
    /^::ffff:(?:7f[\da-f]{2}:|127\.|0:0$)/iu.test(name)
  );
}

function port(url: URL): string {
  return url.port || (url.protocol === "https:" || url.protocol === "wss:" ? "443" : "80");
}

export function parseURL(raw: string): URL | null {
  try {
    return new URL(raw);
  } catch {
    return null;
  }
}

function target(raw: string): URL | null {
  const url = parseURL(raw);
  if (url?.protocol !== "blob:") return url;
  const inner = parseURL(url.pathname);
  return inner && ["http:", "https:"].includes(inner.protocol) ? inner : null;
}

export class NavigationGuard {
  readonly #protected: URL[];
  #policy: NavigationPolicy | undefined;
  #stale = false;

  constructor(origins: readonly string[]) {
    this.#protected = origins.map(origin => new URL(origin));
  }

  update(policy: NavigationPolicy): void {
    if (
      !Number.isSafeInteger(policy.policy_version) ||
      policy.policy_version <= 0 ||
      !Number.isSafeInteger(policy.chain_timeout_ms) ||
      policy.chain_timeout_ms < 1 ||
      policy.chain_timeout_ms > 30_000 ||
      typeof policy.has_required_pre_navigate_hook !== "boolean" ||
      (this.#policy && policy.policy_version <= this.#policy.policy_version)
    ) {
      this.#stale = true;
      return;
    }
    this.#policy = { ...policy };
    this.#stale = false;
  }

  staticAllowed(raw: string, top: boolean): boolean {
    const url = target(raw);
    if (!url) return false;
    if (url.protocol === "about:") return ["blank", "srcdoc"].includes(url.pathname);
    if (url.protocol === "data:") return !top;
    if (!["http:", "https:", "ws:", "wss:"].includes(url.protocol) || !host(url)) return false;
    return !this.#protected.some(
      origin =>
        port(origin) === port(url) &&
        (host(origin) === host(url) || (local(host(origin)) && local(host(url))))
    );
  }

  async allows(
    raw: string,
    top: boolean,
    check: (policy: NavigationPolicy) => Promise<boolean>
  ): Promise<boolean> {
    if (!this.staticAllowed(raw, top)) return false;
    const url = target(raw);
    if (!url) return false;
    if (url.protocol === "about:" || url.protocol === "data:") return true;
    if (!isIP(host(url)) && this.#protected.some(p => port(p) === port(url) && local(host(p)))) {
      try {
        const records = await lookup(host(url), { all: true });
        if (records.length === 0 || records.some(r => local(r.address))) return false;
      } catch {
        return false;
      }
    }
    const policy = this.#policy;
    if (!policy || this.#stale) return false;
    try {
      const allowed = await check(policy);
      return !this.#stale && policy === this.#policy && allowed;
    } catch {
      return !this.#stale && policy === this.#policy && !policy.has_required_pre_navigate_hook;
    }
  }
}
