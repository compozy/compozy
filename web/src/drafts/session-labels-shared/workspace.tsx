import { useState } from "react";
import {
  Button,
  ConfirmDialog,
  HelpTip,
  Input,
  NativeSelect,
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
} from "@compozy/ui";
import {
  SESSION_SIDEBAR_MAX_WIDTH,
  SESSION_SIDEBAR_MIN_WIDTH,
} from "@/systems/session/lib/session-sidebar-width";
import {
  SESSION_SIDEBAR_PANE_FRAME,
  SESSION_SIDEBAR_SPLIT_FRAME,
} from "@/systems/session/components/session-sidebar-frame";
import { Lock, MessageSquare, SquareKanban, WifiOff, X } from "@compozy/ui/icons";
import { SessionViewToggle } from "@/systems/session/components/session-board/session-view-toggle";
import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import {
  SessionListComputerContext,
  type SessionRowComputerInfo,
} from "@/systems/session/lib/session-list-computer";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { LOCAL_COMPUTER } from "@/systems/computers/mocks/remote-computers-fixtures";
import { computerName, machines, remote } from "@/systems/session/mocks/session-labels.fixtures";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";
import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../always-on-agents-shared/transcript";
import { ComputerScopePicker } from "../sessions-by-computer-kit/computer-scope-picker";
import { useLabels, useWorkbench, WorkbenchContext } from "./workbench";
import { SessionRail } from "./list";
import { AssignmentPicker } from "./picker";
import { BoardTransaction } from "./moves";
import { Board } from "./board";
import { Settings } from "./settings";
import type { Entry, Screen } from "./model";

function Conversation({ row }: { row: Entry }) {
  const { s } = useLabels();
  const [messages, setMessages] = useState<Array<{ id: string; text: string }>>([]);
  const blocked = s.viewer || (s.offline && row.computer === "omarchy");
  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-canvas">
      <TranscriptColumn>
        <UserTurn>{row.prompt}</UserTurn>
        <AgentTurn>{row.reply}</AgentTurn>
        {messages.map(m => (
          <UserTurn key={m.id}>{m.text}</UserTurn>
        ))}
        {row.session.board_column === "working" && !blocked && (
          <WorkingLine who={row.session.agent_name === "codex" ? "Codex" : "Claude"} />
        )}
      </TranscriptColumn>
      <DraftComposer
        placeholder={
          blocked
            ? "Read-only session"
            : "Message " + (row.session.agent_name === "codex" ? "Codex" : "Claude") + "…"
        }
        disabled={blocked}
        onSend={value => setMessages([...messages, { id: crypto.randomUUID(), text: value }])}
        runtime={
          row.session.agent_name === "codex" ? { provider: "codex", model: "gpt-5" } : undefined
        }
      />
    </div>
  );
}

function SessionDialog() {
  const { s, patch, canEdit } = useLabels();
  const source = s.rows.find(r => r.id === s.request?.id) ?? s.rows[0]!;
  const [value, setValue] = useState("");
  const newSession = s.request?.kind === "new";
  const move = s.request?.kind === "move";
  const destination = source.computer === "local" ? "omarchy" : "local";
  const possible = s.rows.filter(
    r =>
      r.id !== source.id &&
      r.computer === source.computer &&
      !r.parent &&
      r.shelf === "active" &&
      r.session.workspace_id === source.session.workspace_id
  );
  const close = () => patch({ request: undefined });
  function confirm() {
    if (move) {
      if (!possible.some(r => r.id === value)) return;
      patch({
        rows: s.rows.map(r => (r.id === source.id ? { ...r, parent: value, pinned: false } : r)),
        expanded: [...s.expanded, value],
        openRosters: s.openRosters.filter(id => id !== value),
        request: undefined,
      });
      return;
    }
    const computer = newSession ? (s.scope === "omarchy" ? "omarchy" : "local") : destination;
    if (!canEdit(computer)) return;
    const id = crypto.randomUUID();
    const row: Entry = {
      ...source,
      id,
      computer,
      labels: [],
      parent: undefined,
      pinned: false,
      shelf: "active",
      session: {
        ...source.session,
        id,
        computerId: computer,
        name: newSession ? value : source.session.name,
        board_column: "working",
        badge: "running",
        archived_at: null,
        later: null,
        updated_at: new Date().toISOString(),
        created_at: new Date().toISOString(),
      },
      ...(newSession ? { prompt: value, reply: "I’m reviewing the project." } : {}),
    };
    patch({
      request: undefined,
      rows: [row, ...s.rows],
      current: id,
      scope: s.scope === "all" ? "all" : computer,
      screen: "list",
      shelf: "active",
      filters: [],
      query: "",
      project: "",
      notice: newSession
        ? undefined
        : { text: "Session copied to " + computerName(computer) + " without labels." },
    });
  }
  return (
    <ConfirmDialog
      open
      tone="neutral"
      title={
        newSession
          ? "New session"
          : move
            ? "Move under another session"
            : "Move to " + computerName(destination) + "?"
      }
      description={
        newSession
          ? "What should the agent work on?"
          : move
            ? "Choose the session “" + source.session.name + "” moves under."
            : "A separate copy opens on " + computerName(destination) + "."
      }
      body={
        newSession ? (
          <Input
            value={value}
            aria-label="First message"
            onChange={e => setValue(e.target.value)}
          />
        ) : move ? (
          <NativeSelect
            aria-label="Parent session"
            value={value}
            onChange={e => setValue(e.target.value)}
          >
            <option value="">
              {possible.length ? "Choose a session" : "No other top-level sessions in this project"}
            </option>
            {possible.map(r => (
              <option value={r.id} key={r.id}>
                {r.session.name}
              </option>
            ))}
          </NativeSelect>
        ) : undefined
      }
      note={
        newSession || !source.labels.length
          ? undefined
          : move
            ? "The session follows its parent’s labels until you make it top-level again."
            : "Labels stay with the original session on " + computerName(source.computer) + "."
      }
      error={
        !move && !newSession && !canEdit(destination) ? "The destination is offline." : undefined
      }
      cancelLabel="Cancel"
      confirmLabel={newSession ? "Start session" : move ? "Move under" : "Move to computer"}
      confirmButtonProps={{ disabled: newSession || move ? !value.trim() : !canEdit(destination) }}
      onOpenChange={next => {
        if (!next) close();
      }}
      onConfirm={confirm}
    />
  );
}

export function Notices() {
  const { s, patch } = useLabels();
  const offline =
    s.offline && (s.screen === "settings" ? s.owner.startsWith("omarchy") : s.scope !== "local");
  return (
    <>
      {(s.viewer || offline) && (
        <div
          className="flex flex-wrap items-center gap-2 border-b border-line bg-sunken px-4 py-2 text-small-body text-muted-foreground"
          role="status"
        >
          {offline ? (
            <>
              <WifiOff className="size-3.5" />
              {s.screen === "settings"
                ? "omarchy is offline · Read-only"
                : "omarchy is offline · Not counted"}
              <HelpTip label="About offline data" side="bottom">
                {s.screen === "settings"
                  ? "These are the last labels saved from omarchy."
                  : "Saved sessions are read-only until you reconnect."}
              </HelpTip>
              <Button size="xs" variant="outline" onClick={() => patch({ offline: false })}>
                Reconnect
              </Button>
            </>
          ) : (
            <>
              <Lock className="size-3.5" />
              Read-only labels
              <HelpTip label="About label permissions" side="bottom">
                Only an operator can change labels.
              </HelpTip>
            </>
          )}
        </div>
      )}
      {s.notice && (
        <div
          className="flex items-center gap-2 border-b border-line px-3 py-2 text-small-body"
          role="status"
        >
          <span className="min-w-0 flex-1 wrap-anywhere">{s.notice.text}</span>
          {s.notice.retry && (
            <Button variant="outline" size="sm" onClick={s.notice.retry}>
              {s.notice.action ?? "Retry"}
            </Button>
          )}
          <Button
            aria-label="Dismiss"
            size="icon-xs"
            variant="quiet"
            onClick={() => patch({ notice: undefined })}
          >
            <X />
          </Button>
        </div>
      )}
    </>
  );
}
function SessionsWindow() {
  const { s, patch, board, current, changeScope, targets } = useLabels();
  const phone = useMediaQuery("(max-width: 639.98px)");
  const [hidden, setHidden] = useState(false);
  const rail = phone ? !s.focusSession : !hidden;
  const remoteInfo: SessionRowComputerInfo = {
    ...remote,
    offline: s.offline,
    canOperate: !s.viewer && !s.offline,
  };
  const byComputer = new Map<string, SessionRowComputerInfo>();
  for (const r of s.rows) {
    if (r.computer === "omarchy") byComputer.set(sessionRowKeyFor(r.session), remoteInfo);
  }
  const sessionsByComputer = new Map<string, (typeof s.rows)[number]["session"][]>();
  for (const host of machines) {
    const list: (typeof s.rows)[number]["session"][] = [];
    for (const r of s.rows) {
      if (r.computer === host && r.shelf === "active" && !(s.offline && host === "omarchy")) {
        list.push(r.session);
      }
    }
    sessionsByComputer.set(host, list);
  }
  const controls = (
    <span className="flex min-w-0 items-center gap-2">
      <SessionViewToggle
        value={s.screen === "kanban" ? "kanban" : "list"}
        onValueChange={screen =>
          patch({ screen, selected: [], picks: [], shelf: "active", focusSession: false })
        }
      />
      <ComputerScopePicker
        local={LOCAL_COMPUTER}
        computers={[
          s.offline ? { ...remote, status: "offline", lastConnectedLabel: "12m ago" } : remote,
        ]}
        sessionsByComputer={sessionsByComputer}
        value={s.scope}
        onChange={scope => {
          changeScope(scope === "local" ? "local" : scope === "omarchy" ? "omarchy" : "all");
        }}
      />
    </span>
  );
  const needsYou = s.rows.filter(
    r => r.session.board_column === "needs_you" && !(r.computer === "omarchy" && s.offline)
  ).length;
  const title = board ? "Sessions" : current.session.name;
  return (
    <DraftShell
      app="sessions"
      title={phone && rail ? "Sessions" : title}
      scope="All projects"
      sessionBadge={needsYou}
      glyph={board ? <SquareKanban /> : <MessageSquare />}
      leading={
        board || phone ? undefined : (
          <WorkspaceBadge
            identity={{ kind: "project", name: current.session.workspace_id }}
            variant="chrome"
          />
        )
      }
      tabs={
        phone
          ? undefined
          : [
              {
                id: "sessions",
                title: "Sessions",
                glyph: <MessageSquare className="size-3.5" />,
                pending: needsYou,
              },
            ]
      }
      topbar={{
        overflow: phone ? undefined : controls,
        toolbar: phone ? controls : undefined,
        actions: board ? undefined : (
          <SessionPanelToggle
            panel="sidebar"
            open={rail}
            onToggle={() => (phone ? patch({ focusSession: rail }) : setHidden(!hidden))}
          />
        ),
      }}
    >
      <SessionListComputerContext value={byComputer}>
        <Notices />
        {board ? (
          <Board />
        ) : phone ? (
          rail ? (
            <SessionRail />
          ) : (
            <Conversation row={current} key={current.id} />
          )
        ) : (
          <ResizablePanelGroup orientation="horizontal" className={SESSION_SIDEBAR_SPLIT_FRAME}>
            {rail && (
              <>
                <ResizablePanel
                  id="sessions-list"
                  defaultSize={340}
                  minSize={SESSION_SIDEBAR_MIN_WIDTH}
                  maxSize={SESSION_SIDEBAR_MAX_WIDTH}
                  groupResizeBehavior="preserve-pixel-size"
                  style={{ overflow: "hidden" }}
                >
                  <SessionRail />
                </ResizablePanel>
                <ResizableHandle aria-label="Resize sessions sidebar" />
              </>
            )}
            <ResizablePanel
              id="conversation"
              minSize="50%"
              className={SESSION_SIDEBAR_PANE_FRAME}
              style={{ overflow: "hidden" }}
            >
              <Conversation row={current} key={current.id} />
            </ResizablePanel>
          </ResizablePanelGroup>
        )}
        {s.picks.length > 0 && targets.length > 0 && !s.viewer && (
          <AssignmentPicker key={s.picks.join("-")} />
        )}
        {s.request && <SessionDialog />}
      </SessionListComputerContext>
    </DraftShell>
  );
}
export function LabelsWorkspace({
  screen,
  state,
  role,
}: {
  screen: Screen;
  state: string;
  role: string | null;
}) {
  const workbench = useWorkbench(screen, state, role === "viewer");
  return (
    <WorkbenchContext value={workbench}>
      <BoardTransaction />
      {workbench.s.screen === "settings" ? <Settings notices={<Notices />} /> : <SessionsWindow />}
    </WorkbenchContext>
  );
}
