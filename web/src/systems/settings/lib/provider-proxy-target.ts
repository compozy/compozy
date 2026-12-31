/** What a link to the Provider proxy group opens. `management-key` also opens the form at that key. */
export type ProviderProxyTarget = "open" | "management-key";

const PROXY_SEARCH_KEY = "proxy";

/** Settings › Providers at the Provider proxy group. The search names a target, never a key. */
export function providerProxySettingsSearch(target: ProviderProxyTarget): Record<string, string> {
  return { [PROXY_SEARCH_KEY]: target };
}

/** The target that a Settings › Providers route names, or undefined when it names none. */
export function providerProxyTargetFromSearch(
  search: Record<string, unknown>
): ProviderProxyTarget | undefined {
  const target = search[PROXY_SEARCH_KEY];
  return target === "open" || target === "management-key" ? target : undefined;
}

/** The route search after the page used the target, so a reload does not open the form again. */
export function withoutProviderProxyTarget(
  search: Record<string, unknown>
): Record<string, unknown> {
  const { [PROXY_SEARCH_KEY]: _used, ...rest } = search;
  return rest;
}
