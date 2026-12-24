import { lookup } from "node:dns/promises";
import { isIP } from "node:net";

export interface NavigationPolicy {
  policy_version: number;
  has_required_pre_navigate_hook: boolean;
  chain_timeout_ms: number;
  /** The workspaces with a `browser.pre_navigate` hook. An older daemon does not send them. */
  hook_workspaces?: string[];
}

/** What the app knows about the page that sends a request. */
export interface RequestingPage {
  /** Unset until the daemon names the workspace of the tab. */
  workspace: () => string | undefined;
  /** The policy version under which the daemon itself permitted the current document. */
  permittedBy: number | undefined;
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
      (policy.hook_workspaces !== undefined && !Array.isArray(policy.hook_workspaces)) ||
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

  /** The port of a CompozyOS listener. Only the daemon can permit a request to it. */
  #onProtectedPort(url: URL): boolean {
    return this.#protected.some(
      origin => port(origin) === port(url) && (local(host(origin)) || isIP(host(origin)) !== 0)
    );
  }

  /** Whether no hook can decide about a resource, and this policy already permitted its document. */
  #needsNoCheck(policy: NavigationPolicy, page: RequestingPage | undefined): boolean {
    if (page?.permittedBy !== policy.policy_version) return false;
    const workspace = page.workspace();
    if (!workspace || !policy.hook_workspaces) return false;
    return !policy.hook_workspaces.includes(workspace);
  }

  async allows(
    raw: string,
    top: boolean,
    check: (policy: NavigationPolicy) => Promise<boolean>,
    page?: RequestingPage
  ): Promise<boolean> {
    if (!this.staticAllowed(raw, top)) return false;
    const url = target(raw);
    if (!url) return false;
    if (url.protocol === "about:" || url.protocol === "data:") return true;
    const policy = this.#policy;
    if (!policy || this.#stale) return false;
    const guarded = this.#onProtectedPort(url);
    // An older daemon can permit a name after its own lookup is late. Remove in v0.10.0.
    if (guarded && !policy.hook_workspaces && !isIP(host(url))) {
      try {
        const records = await lookup(host(url), { all: true });
        if (records.length === 0 || records.some(r => local(r.address))) return false;
      } catch {
        return false;
      }
    }
    if (!top && !guarded && this.#needsNoCheck(policy, page)) return true;
    let permitted = false;
    let late = false;
    try {
      permitted = await check(policy);
    } catch {
      late = true;
    }
    if (this.#stale || policy !== this.#policy) return false;
    // Only an optional hook can be late without an effect. Its silence never opens a protected port.
    const allowed = permitted || (late && !guarded && !policy.has_required_pre_navigate_hook);
    if (top && page && allowed) page.permittedBy = permitted ? policy.policy_version : undefined;
    return allowed;
  }
}
