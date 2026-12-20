import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
export function directAddress(input: string) {
  const value = input.trim();
  if (!value) return null;
  const local = /^(localhost|127\.0\.0\.1|\[::1\])([:/]|$)/i.test(value);
  const explicit = /^[a-z][\w+.-]*:/i.test(value);
  const host = /^[^\s/:]+\.[^\s/:]+(:\d+)?(\/|$)/.test(value);
  if (local) return "http://" + value;
  if (host) return "https://" + value;
  return explicit ? value : undefined;
}

export function browserAddress(input: string, searchUrl = "https://duckduckgo.com/?q=%s") {
  const value = input.trim();
  if (!value) return null;
  const address = directAddress(value) ?? searchUrl.replaceAll("%s", encodeURIComponent(value));
  try {
    const url = new URL(address);
    if (!["https:", "http:"].includes(url.protocol) || url.username || url.password) return null;
    return url.href;
  } catch {
    return null;
  }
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
