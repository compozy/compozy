import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import type { TerminalLink } from "@compozy/ui";
import { detectFilePath, resolveRootRelative } from "@/lib/file-path-links";
import type { TerminalInfo } from "../types";
import type { TerminalWindowActions } from "./terminal-window-actions";

export interface TerminalFileTarget {
  path: string;
  worktreeId: string | null;
  line?: number;
  column?: number;
}

export interface TerminalFileRoot {
  root: string;
  worktreeId: string | null;
  windows: boolean;
}

export interface TerminalDirectoryTarget {
  path: string;
  worktreeId: string | null;
}

const WINDOWS_ROOT = /^[a-z]:[\\/]/i;
const UNSAFE_TEXT = /[\p{Cc}\p{Cf}]/u;

function normalized(path: string, windows: boolean) {
  const value = windows ? path.replaceAll("\\", "/").toLowerCase() : path;
  return value.replace(/\/+$/, "");
}

/** A live cwd can leave the launch checkout. Only the daemon may follow symlinks. */
export function terminalDirectoryTarget(
  root: TerminalFileRoot | null,
  cwd: string
): TerminalDirectoryTarget | null {
  if (!root || !cwd || UNSAFE_TEXT.test(cwd) || cwd.startsWith("//")) return null;
  if (root.windows ? !WINDOWS_ROOT.test(cwd) : !cwd.startsWith("/") || cwd.includes("\\"))
    return null;
  if (normalized(cwd, root.windows) === normalized(root.root, root.windows)) {
    return { worktreeId: root.worktreeId, path: "" };
  }
  const resolved = resolveRootRelative(
    { path: cwd, raw: cwd, relative: false },
    { root: root.root },
    root
  );
  return resolved.inside && !resolved.path.includes("\\")
    ? { path: resolved.path, worktreeId: root.worktreeId }
    : null;
}

export function terminalDirectoryLabel(cwd: string, target: TerminalDirectoryTarget | null) {
  const parts = (target?.path || cwd).split(/[\\/]/).filter(Boolean);
  if (!parts.length) return cwd;
  if (target?.path === "") return parts.at(-1) ?? cwd;
  if (target && parts.length <= 3) return target.path;
  return (parts.length > 2 ? "…/" : "") + parts.slice(-2).join("/");
}

/** Choose the checkout from the launch path. A later cd cannot change the Files root. */
export function terminalFileRoot(
  terminal: Pick<TerminalInfo, "cwd" | "profile_name">,
  actions: Pick<TerminalWindowActions, "workspaceRoot" | "terminalWorktrees">
): TerminalFileRoot | null {
  const windows = WINDOWS_ROOT.test(terminal.cwd);
  const launch = normalized(terminal.cwd, windows);
  let match: TerminalFileRoot | null = null;
  for (const checkout of actions.terminalWorktrees ?? []) {
    if (checkout.profile !== terminal.profile_name || !checkout.id) continue;
    const path = normalized(checkout.path, windows);
    if (!path || (launch !== path && !launch.startsWith(`${path}/`))) continue;
    if (!match || match.root.length < checkout.path.length) {
      match = { root: checkout.path, worktreeId: checkout.id, windows };
    }
  }
  if (match) return match;
  const root = actions.workspaceRoot;
  if (!root || WINDOWS_ROOT.test(root) !== windows) return null;
  const path = normalized(root, windows);
  if (launch !== path && !launch.startsWith(`${path}/`)) return null;
  return { root, worktreeId: null, windows };
}

export function terminalFileTarget(
  text: string,
  root: TerminalFileRoot,
  cwd?: string
): TerminalFileTarget | null {
  if (UNSAFE_TEXT.test(text) || (!root.windows && text.includes("\\"))) return null;
  const token = detectFilePath(text, "inline_code", root);
  if (!token || token.path.replace(WINDOWS_ROOT, "").includes(":")) return null;
  if (token.relative && (!cwd || !terminalDirectoryTarget(root, cwd))) return null;
  const resolved = resolveRootRelative(token, { root: root.root, workingDir: cwd }, root);
  if (!resolved.inside || resolved.path.includes("\\")) return null;
  return {
    path: resolved.path,
    worktreeId: root.worktreeId,
    line: resolved.line,
    column: resolved.column,
  };
}

function safeWebURL(text: string): string | null {
  if (!/^https?:\/\//i.test(text) || UNSAFE_TEXT.test(text) || text.includes("\\")) return null;
  try {
    const url = new URL(text);
    if (url.username || url.password) return null;
    return url.href;
  } catch {
    return null;
  }
}

function trimPunctuation(raw: string) {
  let text = raw.replace(/^[([{]+/, "").replace(/[.,:;!?]+$/, "");
  for (const [open, close] of [
    ["(", ")"],
    ["[", "]"],
    ["{", "}"],
  ] as const) {
    if (!text.endsWith(close)) continue;
    let balance = 0;
    for (const char of text) {
      if (char === open) balance++;
      else if (char === close) balance--;
    }
    if (balance < 0) text = text.slice(0, balance);
  }
  return text;
}

export interface TerminalFileLinks {
  root: TerminalFileRoot;
  cwd?: string;
  open(target: TerminalFileTarget, source: string): void;
}

/** No filesystem requests on hover. Only an explicit action can open a destination. */
export function terminalLinks(
  line: string,
  locale: Locale,
  files?: TerminalFileLinks
): TerminalLink[] {
  const links: TerminalLink[] = [];
  for (const match of line.matchAll(/[^\s"'<>`]+/gu)) {
    const raw = match[0];
    const text = trimPunctuation(raw);
    if (!text) continue;
    const start = match.index + raw.indexOf(text);
    const end = start + text.length;
    const url = safeWebURL(text);
    if (url) {
      links.push({
        start,
        end,
        hint: m.terminal_open_link_hint({}, { locale }),
        actionLabel: m.terminal_open_link({}, { locale }),
        open: () => {
          window.open(url, "_blank", "noopener,noreferrer");
        },
      });
      continue;
    }
    if (!files) continue;
    const target = terminalFileTarget(text, files.root, files.cwd);
    if (!target) continue;
    links.push({
      start,
      end,
      hint: m.terminal_open_file_hint({}, { locale }),
      actionLabel: m.terminal_open_file({}, { locale }),
      open: () => files.open(target, text),
    });
  }
  return links;
}
