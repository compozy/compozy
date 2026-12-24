/** An absolute `http` or `https` URL without credentials, or `undefined`. The lead wrote it. */
export function resultHref(url: string): string | undefined {
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    return undefined;
  }
  if (parsed.protocol !== "https:" && parsed.protocol !== "http:") return undefined;
  return parsed.username || parsed.password ? undefined : parsed.href;
}
