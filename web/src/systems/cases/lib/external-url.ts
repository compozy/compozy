/** Signal and result URLs are untrusted. Only `http` and `https` open, and the host reads first. */
export interface ExternalUrl {
  href: string;
  host: string;
  /** Path, query and fragment, shown after the host. */
  rest: string;
}

export function externalUrl(value: string | undefined): ExternalUrl | null {
  if (!value) return null;
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    return null;
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return null;
  const rest = `${url.pathname === "/" ? "" : url.pathname}${url.search}${url.hash}`;
  return { href: url.href, host: url.host, rest };
}
