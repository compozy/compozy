import { useState } from "react";
import { Button, HelpTip, ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@compozy/ui";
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
import { machines, remote } from "@/systems/session/mocks/session-labels.fixtures";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";
import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { AgentTurn, DraftComposer, TranscriptColumn, UserTurn, WorkingLine } from "./transcript";
import { ComputerScopePicker } from "../sessions-by-computer-kit/computer-scope-picker";
import { useLabels, useWorkbench, WorkbenchContext } from "./workbench";
import { SessionRail } from "./list";
import { AssignmentPicker } from "./picker";
import { BoardTransaction } from "./moves";
import { Board } from "./board";
import { SessionDialog } from "./session-dialog";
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
      />
    </div>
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
function buildWindowComputerMaps(s: ReturnType<typeof useLabels>["s"]) {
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
  const needsYou = s.rows.filter(
    r => r.session.board_column === "needs_you" && !(r.computer === "omarchy" && s.offline)
  ).length;
  return { byComputer, sessionsByComputer, needsYou };
}

function SessionsWindowContent({
  board,
  phone,
  rail,
  current,
}: {
  board: boolean;
  phone: boolean;
  rail: boolean;
  current: Entry;
}) {
  if (board) return <Board />;
  if (phone) return rail ? <SessionRail /> : <Conversation row={current} key={current.id} />;
  return (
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
  );
}

function SessionsWindowControls({
  sessionsByComputer,
}: {
  sessionsByComputer: Map<string, ReturnType<typeof useLabels>["s"]["rows"][number]["session"][]>;
}) {
  const { s, patch, changeScope } = useLabels();
  const peer = s.offline
    ? { ...remote, status: "offline" as const, lastConnectedLabel: "12m ago" }
    : remote;
  return (
    <span className="flex min-w-0 items-center gap-2">
      <SessionViewToggle
        value={s.screen === "kanban" ? "kanban" : "list"}
        onValueChange={screen =>
          screen !== "map" &&
          patch({ screen, selected: [], picks: [], shelf: "active", focusSession: false })
        }
      />
      <ComputerScopePicker
        local={LOCAL_COMPUTER}
        computers={[peer]}
        sessionsByComputer={sessionsByComputer}
        value={s.scope}
        onChange={scope => {
          changeScope(scope === "local" ? "local" : scope === "omarchy" ? "omarchy" : "all");
        }}
      />
    </span>
  );
}

function deriveSessionsWindowChrome({
  board,
  phone,
  rail,
  sessionName,
  picksCount,
  targetsCount,
  viewer,
}: {
  board: boolean;
  phone: boolean;
  rail: boolean;
  sessionName: string;
  picksCount: number;
  targetsCount: number;
  viewer: boolean;
}) {
  return {
    title: board || (phone && rail) ? "Sessions" : sessionName,
    showPicker: picksCount > 0 && targetsCount > 0 && !viewer,
    showLeading: !board && !phone,
  };
}

function SessionsWindow() {
  const { s, patch, board, current, targets } = useLabels();
  const phone = useMediaQuery("(max-width: 639.98px)");
  const [hidden, setHidden] = useState(false);
  const rail = phone ? !s.focusSession : !hidden;
  const { byComputer, sessionsByComputer, needsYou } = buildWindowComputerMaps(s);
  const chrome = deriveSessionsWindowChrome({
    board,
    phone,
    rail,
    sessionName: current.session.name,
    picksCount: s.picks.length,
    targetsCount: targets.length,
    viewer: s.viewer,
  });
  const controls = <SessionsWindowControls sessionsByComputer={sessionsByComputer} />;
  const toggleSidebar = () => (phone ? patch({ focusSession: rail }) : setHidden(!hidden));
  const tabs = phone
    ? undefined
    : [
        {
          id: "sessions",
          title: "Sessions",
          glyph: <MessageSquare className="size-3.5" />,
          pending: needsYou,
        },
      ];
  return (
    <DraftShell
      app="sessions"
      title={chrome.title}
      scope="All projects"
      sessionBadge={needsYou}
      glyph={board ? <SquareKanban /> : <MessageSquare />}
      leading={
        chrome.showLeading ? (
          <WorkspaceBadge
            identity={{ kind: "project", name: current.session.workspace_id }}
            variant="chrome"
          />
        ) : undefined
      }
      tabs={tabs}
      topbar={{
        overflow: phone ? undefined : controls,
        toolbar: phone ? controls : undefined,
        actions: board ? undefined : (
          <SessionPanelToggle panel="sidebar" open={rail} onToggle={toggleSidebar} />
        ),
      }}
    >
      <SessionListComputerContext value={byComputer}>
        <Notices />
        <SessionsWindowContent board={board} phone={phone} rail={rail} current={current} />
        {chrome.showPicker && <AssignmentPicker key={s.picks.join("-")} />}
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
