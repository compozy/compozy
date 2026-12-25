import { cn } from "@compozy/ui";
import {
  AppWindow,
  ArrowRightLeft,
  Bell,
  Bot,
  FileDiff,
  FilePlus2,
  FileText,
  FolderOpen,
  FolderSearch,
  GitBranch,
  Globe,
  LibraryBig,
  ListChecks,
  MessageCircleQuestion,
  MessagesSquare,
  MousePointerClick,
  Network,
  PackageSearch,
  Plug,
  Puzzle,
  Radar,
  SearchCode,
  SquareTerminal,
  Terminal,
  Trash2,
  Wrench,
  type LucideIcon,
} from "@compozy/ui/icons";
import { GithubLogo, GoogleLogo, LinearLogo, SlackLogo, VercelLogo } from "@compozy/ui/logos";

import { iconWell } from "./transcript-layout";
import type { ToolCategory } from "./types";

const cool = "bg-brand-tint text-brand-strong";
const warm = "bg-attn-tint text-attn";
const info = "bg-info-tint text-info";
const neutral = "border border-line-soft bg-surface-2 text-fg-2";

const icons: Record<ToolCategory, [LucideIcon, string]> = {
  read: [FileText, cool],
  write: [FilePlus2, warm],
  edit: [FileDiff, warm],
  move: [ArrowRightLeft, warm],
  delete: [Trash2, "bg-destructive-tint text-destructive"],
  execute: [SquareTerminal, neutral],
  terminal: [Terminal, neutral],
  search: [SearchCode, cool],
  list: [FolderOpen, cool],
  toolSearch: [PackageSearch, cool],
  browser: [AppWindow, cool],
  fetch: [Globe, cool],
  subagent: [Bot, info],
  session: [MessagesSquare, info],
  swarm: [Network, info],
  worktree: [GitBranch, warm],
  monitor: [Radar, cool],
  skill: [LibraryBig, warm],
  todo: [ListChecks, "bg-success-tint text-success"],
  notify: [Bell, info],
  clarify: [MessageCircleQuestion, info],
  mcp: [Plug, neutral],
  extension: [Puzzle, neutral],
  other: [Wrench, "bg-surface-2 text-muted-foreground"],
};

const logos = {
  github: GithubLogo,
  linear: LinearLogo,
  slack: SlackLogo,
  vercel: VercelLogo,
  google: GoogleLogo,
};

interface ToolIconProps {
  family: ToolCategory;
  server?: string;
  toolName?: string;
}

export function ToolIcon({ family, server, toolName }: ToolIconProps) {
  const [DefaultIcon, tone] = icons[family];
  const brand = server?.toLowerCase();
  const Logo =
    (family === "mcp" || family === "extension") && brand && Object.hasOwn(logos, brand)
      ? logos[brand as keyof typeof logos]
      : undefined;
  let Icon = DefaultIcon;
  if (family === "search" && toolName?.toLowerCase() === "glob") Icon = FolderSearch;
  if (family === "browser" && toolName?.endsWith("browser_act")) Icon = MousePointerClick;

  return (
    <span
      aria-hidden="true"
      data-slot="tool-call-row-icon-well"
      data-family={family}
      className={cn(iconWell, "relative bg-canvas group-hover/disclosure:bg-hover")}
    >
      <span className={cn(iconWell, tone, Logo && "text-fg")}>
        {Logo ? <Logo className="size-3.5" /> : <Icon className="size-3.5" />}
      </span>
    </span>
  );
}
