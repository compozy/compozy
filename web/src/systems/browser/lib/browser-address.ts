export function browserAddress(input: string, searchUrl = "https://duckduckgo.com/?q=%s") {
  const value = input.trim();
  if (!value) return null;
  const local = /^(localhost|127\.0\.0\.1|\[::1\])([:/]|$)/i.test(value);
  const explicit = /^[a-z][\w+.-]*:/i.test(value);
  const host = /^[^\s/:]+\.[^\s/:]+(:\d+)?(\/|$)/.test(value);
  let address = searchUrl.replace("%s", encodeURIComponent(value));
  if (local) address = "http://" + value;
  else if (host) address = "https://" + value;
  else if (explicit) address = value;
  try {
    const url = new URL(address);
    if (!["https:", "http:"].includes(url.protocol) || url.username || url.password) return null;
    return url.href;
  } catch {
    return null;
  }
}
