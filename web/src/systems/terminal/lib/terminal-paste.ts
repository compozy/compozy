const PASTE_CONFIRM_SIZE = 1024;
const PREVIEW_SIZE = 600;
const PREVIEW_LINES = 8;

export function pasteNeedsConfirmation(text: string) {
  return text.length >= PASTE_CONFIRM_SIZE || /[\r\n\t\u2028\u2029]/.test(text);
}

export function pastePreview(text: string) {
  let lines = 1;
  for (let i = 0; i < text.length; i++) {
    if (text[i] === "\r" && text[i + 1] === "\n") continue;
    if (text[i] === "\r" || text[i] === "\n" || text[i] === "\u2028" || text[i] === "\u2029")
      lines++;
  }
  const prefix = text
    .slice(0, PREVIEW_SIZE)
    .replace(/\r\n?/g, "\n")
    .split("\n", PREVIEW_LINES)
    .join("\n");
  return { lines, preview: prefix, truncated: text.length > PREVIEW_SIZE || lines > PREVIEW_LINES };
}

/** An embedded control could terminate bracketed paste or submit a second command. */
export function containsTerminalControl(text: string) {
  return /\p{Cc}/u.test(text.replace(/[\r\n\t]/g, ""));
}

export function quoteTerminalPath(path: string, shell: string): string | null {
  if (!path || /[\p{Cc}\u2028\u2029]/u.test(path)) return null;
  const name = shell
    .split(/[\\/]/)
    .at(-1)
    ?.toLowerCase()
    .replace(/\.exe$/, "");
  if (name === "powershell" || name === "pwsh")
    return "'" + path.replace(/['\u2018\u2019\u201a\u201b]/gu, quote => quote + quote) + "'";
  if (name === "cmd") {
    // CMD expands variables even inside double quotes. Reject ambiguous names.
    return /["%!]/.test(path) ? null : '"' + path + '"';
  }
  if (name === "fish") return "'" + path.replaceAll("\\", "\\\\").replaceAll("'", "\\'") + "'";
  return "'" + path.replaceAll("'", "'\\''") + "'";
}

function pathFromURI(uri: string) {
  try {
    const url = new URL(uri);
    if (url.protocol !== "file:" || (url.hostname && url.hostname !== "localhost")) return null;
    const path = decodeURIComponent(url.pathname);
    if (path.startsWith("//") || path.startsWith("/\\")) return null;
    return /^\/[a-z]:\//i.test(path) ? path.slice(1) : path;
  } catch {
    return null;
  }
}

export function terminalDropText(
  data: { files: ArrayLike<File>; getData(type: string): string },
  shell: string,
  nativePath?: (file: File) => string
): string | null {
  const paths: (string | null)[] = [];
  if (data.files.length) {
    for (const file of Array.from(data.files)) {
      paths.push(nativePath?.(file) || file.webkitRelativePath || file.name);
    }
  } else {
    for (const uri of data.getData("text/uri-list").split(/\r?\n/)) {
      if (uri && !uri.startsWith("#")) paths.push(pathFromURI(uri));
    }
  }
  const quoted = paths.map(path => path && quoteTerminalPath(path, shell));
  return quoted.length && quoted.every(Boolean) ? quoted.join(" ") : null;
}
