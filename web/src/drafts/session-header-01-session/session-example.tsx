import { useRef, useState } from "react";
import { Button, ResizableDrawer, Sheet, SheetContent, SheetTitle, cn } from "@compozy/ui";
import { Clock, MessageSquare, WifiOff } from "@compozy/ui/icons";
import type { SessionBoardCardProps } from "@/systems/session/components/session-board/session-board-card";
import { SessionBoardCardView } from "@/systems/session/components/session-board/session-board-card-view";
import { SessionBoardCardSlot } from "@/systems/session/components/session-board/session-board-card-slot";
import { SessionsBoardColumnsRow } from "@/systems/session/components/session-board/sessions-board-columns-row";
import { SESSIONS_BOARD_SCROLLER } from "@/systems/session/components/session-board/sessions-board-frame";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { buildRemoteBoardColumns } from "../remote-computers-06-sessions/hooks/use-remote-kanban-view";
import { RemoteSessionsSidebar } from "../remote-computers-shared-sessions/remote-sessions-sidebar";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../session-labels-shared/transcript";
import {
  sessionSource,
  worktreeBlocked,
  initialSession,
  linkedWork,
  sessions,
  studio,
  type Example,
  type ExampleMessage,
} from "@/systems/session/mocks/session-header-fixtures";
import { sessionHeader } from "./session-header-slot";
import { ViewOptions, type HeaderProps, type Mode, type Panel } from "./header";
import { SessionPanel } from "./panels";

import { SessionContinueDivider } from "@/systems/session/components/session-continue-divider";
import { SESSION_LINK_SETS } from "@/systems/session/mocks/session-links-fixtures";
import { useFixtureLinks } from "../always-on-agents-shared/hooks/use-fixture-links";
import { FixtureLinkDialog } from "../always-on-agents-shared/fixture-link-dialog";
import { hasSessionSignals } from "./header-state";
import { SessionSignals } from "./signals";

const DRAWER_BREAKPOINT = 1160;

function ExampleCard({ session, current, workspaceName, onOpen }: SessionBoardCardProps) {
  return (
    <SessionBoardCardView
      session={session}
      current={current}
      workspaceName={workspaceName}
      onOpen={onOpen}
      runtime={boardRuntimeFixture(session)}
    />
  );
}

function Board({
  rows,
  current,
  select,
}: {
  rows: Example[];
  current: string;
  select: (id: string) => void;
}) {
  const [now] = useState(Date.now);
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>(() => ({
    needs_you: !rows.some(row => row.column === "needs_you"),
  }));
  const byId = new Map(rows.map(row => [row.id, row]));
  const columns = buildRemoteBoardColumns(rows).map(column => ({
    ...column,
    sessions: column.sessions.map(session => {
      const row = byId.get(session.id)!;
      return {
        ...session,
        ...linkedWork(row),
        updated_at: new Date(now - row.minutesAgo * 60_000).toISOString(),
      };
    }),
  }));
  return (
    <div className={SESSIONS_BOARD_SCROLLER}>
      <SessionBoardCardSlot value={ExampleCard}>
        <SessionsBoardColumnsRow
          columns={columns}
          currentSessionId={current}
          collapsedColumns={collapsed}
          layout="fill"
          onColumnCollapsedChange={(id, next) => setCollapsed({ ...collapsed, [id]: next })}
          workspaceNameOf={session => byId.get(session.id)?.project ?? null}
          onOpen={session => select(session.id)}
        />
      </SessionBoardCardSlot>
    </div>
  );
}

function Conversation({ options, messages }: { options: HeaderProps; messages: ExampleMessage[] }) {
  const { active, send } = options;
  const { closed, disabled, working, placeholder } = conversationState(options);
  return (
    <div className="flex min-w-0 flex-1 flex-col">
      {options.phone && hasSessionSignals(active) && (
        <div
          role="status"
          className="flex flex-wrap items-center gap-2 border-b border-line px-3 py-2"
        >
          <SessionSignals options={options} />
        </div>
      )}
      <SessionAvailability options={options} />
      <TranscriptColumn className="max-w-4xl gap-5">
        {options.origin && (
          <SessionContinueDivider origin={options.origin} onOpenSource={options.select} />
        )}
        {active.prompt && (
          <>
            <UserTurn>{active.prompt}</UserTurn>
            <p className="flex items-center gap-2 text-small-body text-muted-foreground">
              <Clock className="size-3.5" />
              Worked for 1m 46s · Used 4 tools
            </p>
            <AgentTurn>{active.answer}</AgentTurn>
            {active.id === "swarm" && (
              <AgentTurn>
                {"**PR #2347** · 9 checks passed and 5 are pending. No review threads remain open."}
              </AgentTurn>
            )}
            {active.id === "design" && (
              <AgentTurn>
                {"**PR #94** merged. The next two slices can now use the same rules."}
              </AgentTurn>
            )}
          </>
        )}
        {messages.map(message => (
          <UserTurn key={message.id}>{message.text}</UserTurn>
        ))}
        {working && <WorkingLine who={active.agent} />}
      </TranscriptColumn>
      {!closed && <DraftComposer disabled={disabled} onSend={send} placeholder={placeholder} />}
    </div>
  );
}

function newSession(scope: string): Example | undefined {
  const template = scope === studio.id ? sessions[0] : sessions.find(row => row.id === "copy");
  if (!template) return;
  return {
    ...template,
    id: crypto.randomUUID(),
    title: "New session",
    answer: "",
    prompt: "",
    prNumber: undefined,
    panels: undefined,
    sideChats: undefined,
    branch: undefined,
    state: "idle" as const,
    column: "in_review" as const,
    updatedLabel: "now",
    minutesAgo: 0,
  };
}

function useExampleSessions(state: string, scope: string, offline: boolean) {
  const [rows, setRows] = useState<Example[]>(sessions);
  const [id, setId] = useState(() => initialSession(state));

  const [stops, setStops] = useState<Record<string, boolean>>({});
  const [notes, setNotes] = useState<Record<string, ExampleMessage[]>>({});
  const all = rows.map(row => ({
    ...row,
    computerOffline: !row.isLocal && offline,
    ...(stops[row.id] ? { state: "idle" as const, column: "in_review" as const } : {}),
  }));
  const visible = all.filter(item => scope === "all" || item.computerId === scope);
  const active = all.find(item => item.id === id) ?? all[0];
  if (!active) throw new Error("A session example needs a session.");
  const update = (fields: Partial<Example>) =>
    setRows(current => current.map(row => (row.id === id ? { ...row, ...fields } : row)));

  const stop: HeaderProps["stop"] = processes => {
    if (processes === "terminate" && active.stopContext) {
      update({ stopContext: { ...active.stopContext, runningProcesses: 0, processPorts: [] } });
    }
    setStops({ ...stops, [id]: true });
  };
  const send: HeaderProps["send"] = message => {
    setStops({ ...stops, [id]: false });
    setNotes({
      ...notes,
      [id]: [...(notes[id] ?? []), { id: crypto.randomUUID(), text: message }],
    });
    update({
      state: "running",
      column: "in_progress",
      title: active.title === "New session" ? message : active.title,
    });
  };
  return {
    active,
    all,
    visible,
    update,
    setId,
    stop,
    send,
    stopped: Boolean(stops[id]),
    messages: notes[id] ?? [],
    add: (row: Example) => setRows(current => [row, ...current]),
  };
}

function useSessionExample(state: string, viewer: boolean) {
  const phone = useMediaQuery("(max-width: 719px)");
  const compact = useMediaQuery("(max-width: 1039px)");
  const wide = useMediaQuery("(min-width: 1280px)");
  const [sidebar, setSidebar] = useState(true);
  const [drawer, setDrawer] = useState(false);
  const [scope, setScope] = useState("all");
  const [mode, setMode] = useState<Mode>("list");
  const [offline, setOffline] = useState(() => state.endsWith("offline"));
  const [panel, setPanel] = useState<Panel | null>(null);
  const links = useFixtureLinks(SESSION_LINK_SETS.mixed);
  const [linkDialog, setLinkDialog] = useState(false);
  const { active, all, visible, update, setId, stop, send, stopped, messages, add } =
    useExampleSessions(state, scope, offline);
  const id = active.id;
  const computer = offline
    ? { ...studio, status: "offline" as const, lastConnectedLabel: "12m ago", load: null }
    : studio;
  const openSession = (next: string) => {
    setPanel(null);
    setMode("list");
    setDrawer(false);
    setId(next);
  };
  const select = (next: string) => {
    if (!visible.some(item => item.id === next)) setScope("all");
    openSession(next);
  };
  const create = () => {
    if (viewer) return;
    const next = newSession(scope);
    if (!next) return;
    add(next);
    openSession(next.id);
  };
  const options: HeaderProps = {
    select,
    update,
    links,
    openLinkDialog: () => setLinkDialog(true),
    origin: sessionSource(active, all),
    phone,
    compact,
    wide,
    viewer,
    active,
    all,
    computer,
    rail: compact ? drawer : sidebar,
    toggleRail: () => (compact ? setDrawer(!drawer) : setSidebar(!sidebar)),
    mode,
    setMode: next => {
      setMode(next);
      setPanel(null);
      setDrawer(false);
    },
    scope,
    setScope: next => {
      if (next !== "all" && active.computerId !== next) {
        const first = all.find(row => row.computerId === next);
        if (!first) return;
        setId(first.id);
        setPanel(null);
      }
      setScope(next);
    },
    panel,
    reveal: setPanel,
    menuOpen: state === "a-actions" && id === initialSession(state),
    reconnect: () => setOffline(false),
    stopped,
    stop,
    send,
  };
  return { options, visible, create, linkDialog, setLinkDialog, messages };
}

export function SessionExample({ state, viewer }: { state: string; viewer: boolean }) {
  const { options, visible, create, linkDialog, setLinkDialog, messages } = useSessionExample(
    state,
    viewer
  );
  const { select, mode, active, compact, phone, panel, links, rail, reveal } = options;
  const id = active.id;
  const [width, setWidth] = useState(384);
  const sheet = useRef<HTMLDivElement>(null);
  const list = (
    <RemoteSessionsSidebar
      sessions={visible}
      activeSessionId={id}
      onSelectSession={entry => select(entry.id)}
      canCreate={!viewer}
      onNewSession={create}
    />
  );
  const title = mode === "kanban" ? "Sessions" : active.title;
  return (
    <DraftShell
      app="sessions"
      title={title}
      topbar={sessionHeader(options)}
      scope="All projects"
      sessionBadge={0}
      notifications={0}
      tabs={
        compact ? undefined : [{ id: "work", title, glyph: <MessageSquare className="size-3.5" /> }]
      }
    >
      {mode === "kanban" ? (
        <Board rows={visible} select={select} current={id} />
      ) : (
        <div className="flex min-h-0 min-w-0 flex-1">
          {compact ? (
            <Sheet
              open={rail}
              onOpenChange={open => {
                if (open !== rail) options.toggleRail();
              }}
            >
              <SheetContent
                ref={sheet}
                initialFocus={() =>
                  sheet.current?.querySelector<HTMLElement>('[aria-current="true"]') ?? true
                }
                side="left"
                className="max-w-[92vw] gap-0 p-0 [&>aside]:max-w-full"
                style={{ width: SESSION_SIDEBAR_DEFAULT_WIDTH }}
              >
                <SheetTitle className="flex h-window-head shrink-0 items-center border-b border-line px-4">
                  Sessions
                </SheetTitle>
                {phone && (
                  <div className="flex shrink-0 border-b border-line px-3 py-2">
                    <ViewOptions options={options} inline />
                  </div>
                )}
                {list}
              </SheetContent>
            </Sheet>
          ) : (
            rail && list
          )}
          <div className={cn("flex min-w-0 flex-1", !compact && rail && "border-s border-line")}>
            <ResizableDrawer
              title={panel === "Details" ? "Session details" : panel}
              open={panel !== null}
              onOpenChange={open => {
                if (!open) reveal(null);
              }}
              width={width}
              onWidthChange={setWidth}
              modal={false}
              inlineBreakpoint={DRAWER_BREAKPOINT}
              content={<SessionPanel key={panel} options={options} />}
            >
              <Conversation key={id} options={options} messages={messages} />
            </ResizableDrawer>
          </div>
        </div>
      )}
      {linkDialog && (
        <FixtureLinkDialog items={links.items} onLink={links.add} onOpenChange={setLinkDialog} />
      )}
    </DraftShell>
  );
}

function conversationState({ active, viewer, stopped }: HeaderProps) {
  const offline = active.computerOffline;
  const closed = active.archived || active.superseded || active.move === "moved";
  const disabled = Boolean(
    viewer ||
    offline ||
    active.stream ||
    worktreeBlocked(active) ||
    active.agentMode === "paused" ||
    active.move === "moving" ||
    active.move === "waiting" ||
    closed
  );
  const working =
    !stopped && !offline && !active.stream && !active.move && active.state === "running";
  const placeholder = viewer
    ? "Read-only session"
    : disabled
      ? "Messaging unavailable"
      : "Send a message";
  return { closed, disabled, working, placeholder };
}

function SessionAvailability({ options }: { options: HeaderProps }) {
  const { active, viewer, stopped, reconnect } = options;
  const offline = active.computerOffline;
  if (!offline && !viewer && !stopped) return null;
  return (
    <div
      role="status"
      className="flex items-center gap-2 border-b border-line bg-sunken px-4 py-2 text-small-body text-muted-foreground"
    >
      {offline ? (
        <>
          <WifiOff className="size-4 shrink-0 text-warning" />
          <span>{active.computerName} is offline. Showing saved messages.</span>
          <Button className="ml-auto" variant="outline" size="xs" onClick={reconnect}>
            Reconnect
          </Button>
        </>
      ) : viewer ? (
        "Read-only session"
      ) : (
        "Session stopped. Send a message to resume."
      )}
    </div>
  );
}
