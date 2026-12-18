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
  StateGlyph,
  TopbarOverflowIcon,
  type TopbarSlotValue,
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
import { ComputerChip } from "@/systems/computers/components/computer-chip";
import { ComputerScopePicker } from "@/systems/computers/components/computer-scope-picker";
import {
  LOCAL_COMPUTER,
  type ComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { SessionViewToggle } from "@/systems/session/components/session-board/session-view-toggle";
import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { ExtensionPanels } from "./panels";
import { SESSION_MENU_ACTIONS } from "@/systems/session/lib/session-menu-actions";
import {
  SessionPrimaryAction,
  SessionStopDialog,
} from "@/systems/session/components/session-primary-action";
import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { TRIAGE } from "../always-on-agents-shared/fixtures";
import type { useFixtureLinks } from "../always-on-agents-shared/hooks/use-fixture-links";
import type { SessionOriginView } from "@/systems/session/lib/session-origin";
import { hasSessionSignals, SessionSignals, OriginLink } from "./signals";
import { WorkLink, showInlineWork } from "./work-menu";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";
import { worktreeBlocked, type Example, type ExtensionPanelName } from "./sessions.fixtures";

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
  stop: () => void;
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

function ListControls({ options }: { options: HeaderProps }) {
  const aligned = options.mode === "list" && options.rail && !options.compact;
  const inline = options.mode === "kanban" ? !options.phone : aligned;
  return (
    <div
      className={
        aligned
          ? "flex h-window-head items-center gap-2 border-r border-line pr-3"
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

function SessionActions({ options, canStop }: { options: HeaderProps; canStop: boolean }) {
  const [confirmStop, setConfirmStop] = useState(false);
  const { active, panel, reveal, viewer, computer, update } = options;
  const agent = active.archived ? undefined : active.agentMode;
  const canRead = !active.userScope && (active.isLocal || computer.scopes.includes("files:read"));
  const terminal = !active.isLocal && !viewer && computer.scopes.includes("terminal:operate");
  const files = canRead && !active.isLocal;
  const offline = Boolean(active.computerOffline);
  const stopContext = active.stopContext;
  const { icon: StopIcon, label: stopLabel } = SESSION_MENU_ACTIONS.stop;
  const closed = active.archived || active.superseded || active.move === "moved";
  const detailsLabel =
    !showInlineWork(options) && active.prNumber
      ? "Session details · #" + active.prNumber
      : "Session details";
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
      <DropdownMenu defaultOpen={options.menuOpen}>
        <DropdownMenuTrigger
          render={
            <Button
              variant="quiet"
              size="icon-sm"
              aria-label="More session actions"
              className="relative"
            />
          }
        >
          <TopbarOverflowIcon />
          {active.seenRequired && (
            <span
              aria-label="Needs attention"
              className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-attn"
            />
          )}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-60" aria-label="Session actions">
          <DropdownMenuGroup>
            <DropdownMenuLabel>Session</DropdownMenuLabel>
            {!active.agentMode &&
              canRead &&
              entry("Changes", FileDiff, offline || worktreeBlocked(active))}
            {!active.agentMode &&
              !active.child &&
              !closed &&
              entry("Side chats", MessagesSquare, viewer || offline)}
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
          {agent && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuGroup>
                <DropdownMenuLabel>Always-on agent</DropdownMenuLabel>
                {entry("Agent", Bot, false, "Open agent")}
                {entry("Heartbeat", Activity)}
                {!viewer && (
                  <>
                    <DropdownMenuItem
                      onClick={() =>
                        update({ agentMode: agent === "paused" ? "active" : "paused" })
                      }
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
          )}
          {canStop && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                data-testid="stop-button"
                disabled={Boolean(active.stream)}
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

export function sessionHeader(options: HeaderProps): TopbarSlotValue {
  const { active, phone, compact, stopped, viewer, computer, reconnect, origin, update } = options;
  const start = <ListControls options={options} />;
  if (options.mode === "kanban") return { start, crumb: "Sessions" };
  const roomy = !compact && (!options.rail || options.wide);
  const showComputer =
    !active.isLocal &&
    !phone &&
    ((active.computerOffline && (!origin || roomy)) ||
      (roomy && !origin && !active.stream && !active.unrestricted && !active.worktree));
  const glyph = stopped ? "stopped" : active.computerOffline ? "idle" : active.state;
  const canControl = !viewer && !active.computerOffline && active.move !== "moved";
  const canStop =
    canControl &&
    !stopped &&
    !active.agentMode &&
    !active.archived &&
    !active.superseded &&
    (!active.move || active.move === "after-turn") &&
    active.state !== "done";
  const showWork = showInlineWork(options);
  const signals = hasSessionSignals(active);
  return {
    start,
    leading:
      roomy && !active.agentMode ? (
        <WorkspaceBadge
          identity={
            active.userScope
              ? { kind: "user", name: "User" }
              : { kind: "project", name: active.project }
          }
          variant="chrome"
        />
      ) : undefined,
    glyph: active.agentMode ? (
      <AgentAvatar
        appearance={TRIAGE.appearance}
        label={active.agent}
        size={20}
        state={active.seenRequired ? "needs-you" : "idle"}
        quietIdle
      />
    ) : (
      <StateGlyph size="sm" state={glyph} label={active.computerOffline ? "Offline" : glyph} />
    ),
    glyphPresentation: "state",
    context:
      origin && !phone && (!active.stream || options.wide) ? (
        <OriginLink options={options} />
      ) : undefined,
    actions: (
      <>
        {showWork && <WorkLink options={options} />}
        {!phone && signals && <SessionSignals options={options} />}
        {showComputer && (
          <ComputerChip
            computer={computer}
            className="border-transparent bg-transparent hover:border-transparent"
            onReconnect={reconnect}
          />
        )}
        {!phone && (showComputer || showWork || signals) && (
          <span aria-hidden className="mx-1 h-4 w-px bg-line" />
        )}
        {canControl && active.archived && (
          <SessionPrimaryAction
            showStopAction={false}
            showUnarchiveAction
            isStopping={false}
            isUnarchiving={false}
            controlsBusy={Boolean(active.stream)}
            onStop={options.stop}
            onUnarchive={() => update({ archived: false, state: "idle", column: "in_review" })}
          />
        )}
        <ExtensionPanels key={"panels-" + active.id} options={options} />
        <SessionActions key={active.id} options={options} canStop={canStop} />
      </>
    ),
  };
}
