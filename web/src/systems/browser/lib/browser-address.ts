import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { isTopLevelDomain } from "./top-level-domains";

export const defaultSearchUrl = "https://duckduckgo.com/?q=%s";

export type AddressProblem = "scheme" | "space" | "port" | "credentials" | "host";
export type ParsedAddress =
  | { kind: "empty" }
  | { kind: "address"; href: string }
  | { kind: "search"; text: string }
  | { kind: "invalid"; problem: AddressProblem };

// These schemes run code, read local data or start another app.
const blockedScheme =
  /^(?:about|blob|chrome|data|file|ftp|javascript|mailto|sms|tel|vbscript|view-source|wss?):\S*$/i;
const ipv4 = /^\d{1,3}(?:\.\d{1,3}){3}$/;
const privateIpv4 = /^(?:0|10|127)\.|^169\.254\.|^192\.168\.|^172\.(?:1[6-9]|2\d|3[01])\./;
const privateIpv6 = /^\[(?:::1\]|f[cd][\da-f]{2}:|fe[89ab][\da-f]:)/i;

/** Hosts that serve plain HTTP even without a port. */
function isLocalHost(host: string) {
  return (
    host === "localhost" ||
    /\.(?:localhost|local)$/.test(host) ||
    (ipv4.test(host) && privateIpv4.test(host)) ||
    privateIpv6.test(host)
  );
}

function parseUrl(value: string): ParsedAddress {
  const [, rest = ""] = /^https?:[\\/]*(.*)$/is.exec(value) ?? [];
  const authority = rest.split(/[\\/?#]/, 1)[0] ?? "";
  if (/\s/.test(authority)) return { kind: "invalid", problem: "space" };
  if (authority.includes("@")) return { kind: "invalid", problem: "credentials" };
  const port = /:(\w*)$/.exec(authority.replace(/^\[.*\]/, ""))?.[1];
  if (port && (!/^\d+$/.test(port) || Number(port) > 65535))
    return { kind: "invalid", problem: "port" };
  try {
    return { kind: "address", href: new URL(value).href };
  } catch {
    return { kind: "invalid", problem: "host" };
  }
}

/** The ASCII form of a typed host, or undefined when it cannot be a host name. */
function asciiHost(host: string) {
  try {
    return new URL("https://" + host).hostname.replace(/\.$/, "");
  } catch {
    return undefined;
  }
}

/**
 * Reads the text of an address field. A known visit makes a bare name such as `node.js` an address.
 */
export function parseAddress(input: string, visited?: (host: string) => boolean): ParsedAddress {
  const value = input.trim();
  if (!value) return { kind: "empty" };
  const search: ParsedAddress = { kind: "search", text: value };
  const target =
    /^(\[[\da-f:.]+\]|[^\s:/?#@[\]\\]+)(?::(\d+))?(?=[/?#]|$)/i.exec(value) ?? undefined;
  if (!target) {
    if (/^https?:/i.test(value)) return parseUrl(value);
    if (/^[a-z][\w+.-]*:\/\//i.test(value) || blockedScheme.test(value))
      return { kind: "invalid", problem: "scheme" };
    // Do not send a typed password to a search engine.
    return /^[^\s/]+:[^\s/]+@/.test(value) ? { kind: "invalid", problem: "credentials" } : search;
  }
  const [prefix, typedHost = "", port] = target;
  const hasPath = value.charAt(prefix.length) === "/";
  const host = asciiHost(typedHost.toLowerCase());
  if (!host) return port || hasPath ? { kind: "invalid", problem: "host" } : search;
  // The URL parser reads `3.14` and `16:9` as short IPv4 addresses.
  if (ipv4.test(host) && !ipv4.test(typedHost)) return search;
  const local = isLocalHost(host);
  if (hasPath && !local && /\s/.test(value) && !/[.:]/.test(prefix)) return search;
  const known =
    local ||
    Boolean(port) ||
    hasPath ||
    ipv4.test(host) ||
    host.startsWith("[") ||
    (host.includes(".") && isTopLevelDomain(host.slice(host.lastIndexOf(".") + 1))) ||
    Boolean(visited?.(host));
  if (!known) return search;
  const http = port ? port !== "443" : local;
  return parseUrl((http ? "http://" : "https://") + value);
}

export function searchAddress(text: string, searchUrl = defaultSearchUrl) {
  const url = searchUrl.replaceAll("%s", encodeURIComponent(text.trim()));
  return browserLocation(url).href || null;
}

export function browserAddress(input: string, searchUrl?: string) {
  const parsed = parseAddress(input);
  if (parsed.kind === "address") return parsed.href;
  return parsed.kind === "search" ? searchAddress(parsed.text, searchUrl) : null;
}

const searchEngines: Record<string, string> = {
  "duckduckgo.com": "DuckDuckGo",
  "www.google.com": "Google",
  "www.bing.com": "Bing",
  "search.brave.com": "Brave",
  "kagi.com": "Kagi",
};

/** The brand of a built-in search engine, or the host of a custom one. */
export function searchEngineName(searchUrl = defaultSearchUrl) {
  const { host } = browserLocation(searchUrl);
  return searchEngines[host] ?? host;
}

export function addressProblemMessage(problem: AddressProblem, locale: Locale = getLocale()) {
  const message = {
    scheme: m.browser_enter_an_http_or_https_address,
    space: m.browser_this_address_has_a_space_in_the_host,
    port: m.browser_the_port_of_this_address_is_not_valid,
    credentials: m.browser_remove_the_user_name_and_password_from_this,
    host: m.browser_the_host_name_of_this_address_is_not,
  }[problem];
  return message({}, { locale });
}

export function browserLocation(address: string) {
  try {
    const { href, host, pathname, port, protocol, username, password } = new URL(address);
    if (host && !username && !password && (protocol === "http:" || protocol === "https:"))
      return { href, host, path: host + (pathname === "/" ? "" : pathname), port };
  } catch {
    // Historical entries can contain a redacted address.
  }
  return { href: "", host: "", path: "", port: "" };
}

export function browserPageTitle(
  title: string | undefined,
  url: string,
  locale: Locale = getLocale()
) {
  const name = title?.trim();
  return name && !/^https?:\/\//i.test(name)
    ? name
    : browserLocation(url).host || m.browser_untitled_page({}, { locale });
}
export async function copyBrowserAddress(url: string) {
  try {
    await navigator.clipboard.writeText(url);
    toast.success(m.browser_address_copied({}, { locale: getLocale() }));
  } catch {
    toast.error(m.browser_could_not_copy_the_address({}, { locale: getLocale() }));
  }
}
