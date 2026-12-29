import type { SessionProcessPolicy } from "@/systems/session/adapters/session-processes-api";
import { useState } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Eyebrow,
  Popover,
  PopoverContent,
  PopoverTrigger,
  TopbarOverflowIcon,
} from "@compozy/ui";
import {
  ChevronDown,
  FileDiff,
  FolderOpen,
  Check,
  CheckCheck,
  Pause,
  Play,
  Archive,
  Activity,
  Bot,
  History,
  Info,
  List,
  MessagesSquare,
  SquareKanban,
  SquareTerminal,
  type LucideIcon,
} from "@compozy/ui/icons";
import { ComputerScopePicker } from "@/systems/computers/components/computer-scope-picker";
import {
  LOCAL_COMPUTER,
  type ComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { SessionViewToggle } from "@/systems/session/components/session-board/session-view-toggle";
import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";

import { SESSION_MENU_ACTIONS } from "@/systems/session/lib/session-menu-actions";
import { SessionStopDialog } from "@/systems/session/components/session-primary-action";
import type { useFixtureLinks } from "../always-on-agents-shared/hooks/use-fixture-links";
import type { SessionOriginView } from "@/systems/session/lib/session-origin";
import { showInlineWork } from "./header-state";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";
import {
  worktreeBlocked,
  type Example,
  type ExtensionPanelName,
} from "@/systems/session/mocks/session-header-fixtures";

export type Panel =
  | "Details"
  | "Changes"
  | "Side chats"
  | "Terminal"
  | "Files"
  | ExtensionPanelName
  | "Move session"
  | "Context"
  | "Heartbeat"
  | "Agent";
export type Mode = "list" | "kanban";
export interface HeaderProps {
  origin: SessionOriginView | null;
  select: (id: string) => void;
  update: (fields: Partial<Example>) => void;
  links: ReturnType<typeof useFixtureLinks>;
  openLinkDialog: () => void;
  rail: boolean;
  toggleRail: () => void;
  mode: Mode;
  setMode: (next: Mode) => void;
  computer: ComputerFixture;
  scope: string;
  setScope: (next: string) => void;
  all: Example[];
  active: Example;
  panel: Panel | null;
  reveal: (panel: Panel | null) => void;
  stop: (processes?: SessionProcessPolicy) => void;
  send: (text: string) => void;
  reconnect: () => void;
  viewer: boolean;
  stopped: boolean;
  compact: boolean;
  phone: boolean;
  wide: boolean;
  menuOpen: boolean;
}

export function ViewOptions({ options, inline }: { options: HeaderProps; inline: boolean }) {
  const { computer, mode, setMode, all, scope, setScope } = options;
  const [open, setOpen] = useState(false);
  const counts = new Map(
    [LOCAL_COMPUTER.id, computer.id].map(id => {
      const rows = all.filter(item => item.computerId === id);
      return [
        id,
        {
          count: rows.some(item => item.computerOffline) ? null : rows.length,
          needsYou: rows.filter(item => item.state === "attention").length,
        },
      ];
    })
  );
  const scopeLabel =
    scope === "all"
      ? "All computers"
      : scope === LOCAL_COMPUTER.id
        ? "This computer"
        : computer.name;
  const controls = (
    <>
      <SessionViewToggle
        value={mode}
        onValueChange={next => {
          if (next === "map") return;
          setMode(next);
          setOpen(false);
        }}
      />
      <ComputerScopePicker
        local={LOCAL_COMPUTER}
        computers={[computer]}
        countsByComputer={counts}
        value={scope}
        onChange={next => {
          setScope(next);
          setOpen(false);
        }}
        onReconnect={options.reconnect}
      />
    </>
  );
  if (inline)
    return <div className="flex min-w-0 flex-1 items-center justify-between gap-2">{controls}</div>;
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={<Button variant="quiet" size="sm" aria-label="Session view" className="gap-1.5" />}
      >
        {mode === "list" ? <List /> : <SquareKanban />}
        {!options.phone && (mode === "list" ? "List" : "Kanban")}
        {scope !== "all" && <span className="text-muted-foreground">· {scopeLabel}</span>}
        <ChevronDown className="size-3" />
      </PopoverTrigger>
      <PopoverContent
        align="start"
        aria-label="Session view"
        className="flex w-auto flex-col items-start gap-3 p-3"
      >
        <Eyebrow>Session view</Eyebrow>
        {controls}
      </PopoverContent>
    </Popover>
  );
}

export function ListControls({ options }: { options: HeaderProps }) {
  const aligned = options.mode === "list" && options.rail && !options.compact;
  const inline = options.mode === "kanban" ? !options.phone : aligned;
  return (
    <div
      className={
        aligned
          ? "flex h-window-head items-center gap-2 border-e border-line pe-3"
          : "flex items-center gap-1"
      }
      style={aligned ? { width: `calc(${SESSION_SIDEBAR_DEFAULT_WIDTH}px - 1rem)` } : undefined}
    >
      {options.mode === "list" && (
        <SessionPanelToggle panel="sidebar" open={options.rail} onToggle={options.toggleRail} />
      )}
      {(!options.phone || options.mode === "kanban") && (
        <ViewOptions options={options} inline={inline} />
      )}
    </div>
  );
}

export function SessionActions({ options, canStop }: { options: HeaderProps; canStop: boolean }) {
  const [confirmStop, setConfirmStop] = useState(false);
  const { active } = options;
  const stopContext = active.stopContext;
  const { icon: StopIcon, label: stopLabel } = SESSION_MENU_ACTIONS.stop;
  return (
    <>
      <DropdownMenu defaultOpen={options.menuOpen}>
        <DropdownMenuTrigger
          render={
            <Button
              variant="quiet"
              size="icon-sm"
              aria-label="More session actions"
              aria-description={active.seenRequired ? "Needs attention" : undefined}
              className="relative"
            />
          }
        >
          <TopbarOverflowIcon />
          {active.seenRequired && (
            <span
              aria-hidden
              className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-attn"
            />
          )}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-60" aria-label="Session actions">
          <ActionGroups options={options} />
          {canStop && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                data-testid="stop-button"
                onClick={() => (stopContext ? setConfirmStop(true) : options.stop())}
              >
                <StopIcon />
                {stopLabel}
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {canStop && stopContext && (
        <SessionStopDialog
          open={confirmStop}
          onOpenChange={setConfirmStop}
          {...stopContext}
          onStop={options.stop}
        />
      )}
    </>
  );
}

function ActionGroups({ options }: { options: HeaderProps }) {
  const { active, panel, reveal, viewer, update } = options;

  const { showChanges, terminal, files, offline, showChats, detailsLabel } =
    actionVisibility(options);
  function entry(name: Panel, Icon: LucideIcon, disabled = false, label: string = name) {
    const open = panel === name;
    return (
      <DropdownMenuItem disabled={disabled} onClick={() => reveal(open ? null : name)}>
        <Icon />
        {label}
        {name === "Side chats" && Boolean(active.sideChats?.length) && (
          <span className="ml-auto text-muted-foreground tabular-nums">
            {active.sideChats?.length}
          </span>
        )}
        {open && <Check className="ml-auto" />}
      </DropdownMenuItem>
    );
  }
  return (
    <>
      <DropdownMenuGroup>
        <DropdownMenuLabel>Session</DropdownMenuLabel>
        {showChanges && entry("Changes", FileDiff, offline || worktreeBlocked(active))}
        {showChats && entry("Side chats", MessagesSquare, viewer || offline)}
        {active.superseded && entry("Context", History)}
        {entry("Details", Info, false, detailsLabel)}
        {active.seenRequired && !viewer && (
          <DropdownMenuItem
            onClick={() => update({ seenRequired: false, state: "idle", column: "in_review" })}
          >
            <CheckCheck />
            Mark as seen
          </DropdownMenuItem>
        )}
      </DropdownMenuGroup>
      {(terminal || files) && (
        <>
          <DropdownMenuSeparator />
          <DropdownMenuGroup>
            <DropdownMenuLabel className="tracking-normal normal-case">
              {active.computerName}
            </DropdownMenuLabel>
            {terminal && entry("Terminal", SquareTerminal, offline)}
            {files && entry("Files", FolderOpen, offline)}
          </DropdownMenuGroup>
        </>
      )}
      <AgentActions options={options} />
    </>
  );
}
function AgentActions({ options }: { options: HeaderProps }) {
  const { active, viewer, update, reveal } = options;
  const agent = active.archived ? undefined : active.agentMode;
  if (!agent) return null;
  return (
    <>
      <DropdownMenuSeparator />
      <DropdownMenuGroup>
        <DropdownMenuLabel>Always-on agent</DropdownMenuLabel>
        <DropdownMenuItem onClick={() => reveal(options.panel === "Agent" ? null : "Agent")}>
          <Bot /> Open agent {options.panel === "Agent" && <Check className="ml-auto" />}
        </DropdownMenuItem>
        <DropdownMenuItem
          onClick={() => reveal(options.panel === "Heartbeat" ? null : "Heartbeat")}
        >
          <Activity /> Heartbeat {options.panel === "Heartbeat" && <Check className="ml-auto" />}
        </DropdownMenuItem>
        {!viewer && (
          <>
            <DropdownMenuItem
              onClick={() => update({ agentMode: agent === "paused" ? "active" : "paused" })}
            >
              {agent === "paused" ? (
                <>
                  <Play />
                  Resume
                </>
              ) : (
                <>
                  <Pause />
                  Pause
                </>
              )}
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={() => {
                update({
                  archived: true,
                  seenRequired: false,
                  state: "done",
                  column: "done",
                });
                reveal(null);
              }}
            >
              <Archive />
              Archive
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuGroup>
    </>
  );
}
function actionVisibility(options: HeaderProps) {
  const { active, computer, viewer } = options;
  const canRead = !active.userScope && (active.isLocal || computer.scopes.includes("files:read"));
  const terminal = !active.isLocal && !viewer && computer.scopes.includes("terminal:operate");
  const files = canRead && !active.isLocal;
  const offline = Boolean(active.computerOffline);
  const closed = active.archived || active.superseded || active.move === "moved";
  const detailsLabel =
    !showInlineWork(options) && active.prNumber
      ? "Session details · #" + active.prNumber
      : "Session details";
  return {
    showChanges: !active.agentMode && canRead,
    terminal,
    files,
    offline,
    showChats: !active.agentMode && !active.child && !closed,
    detailsLabel,
  };
}
