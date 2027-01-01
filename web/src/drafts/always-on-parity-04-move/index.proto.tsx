import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { ArrowRight, PanelRight, TriangleAlert } from "@compozy/ui/icons";
import { useEffect, useState } from "react";

import { Alert, Button, Pill, Spinner } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { SessionsWindow } from "../always-on-agents-shared/session-frame";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
} from "../always-on-agents-shared/transcript";
import { COMPANION_COPY } from "../always-on-parity-shared/companion-copy";
import { CompanionPanel, type MoveNotice } from "../always-on-parity-shared/companion-panel";
import { TALK } from "../always-on-parity-shared/conversation";
import { DAY } from "../always-on-parity-shared/day";
import { DayCard } from "../always-on-parity-shared/day-card";
import { DraftLanguage, useDraftCopy } from "../always-on-parity-shared/locale";
import { ASSISTANT, PROJECT, railGroups, SESSIONS } from "../always-on-parity-shared/world";
import { RightRegion } from "../swarm-shared/right-region";
import { AgentMenu } from "./agent-menu";
import { HERE, STUDIO } from "./computers";
import { MOVE_COPY, type MoveCopy } from "./copy";
import { MoveDialog, type MovePhase } from "./move-dialog";
import { ElsewhereDialog, RestoreDialog } from "./restore-dialog";

export const meta = definePrototype({
  title: "Move an agent",
  spec: "always-on-parity",
  surface: "Move to another computer (S31)",
  route: "/sessions/sess-main-assistant",
  states: [
    { id: "plan", label: "What moves, what to connect again, what stays" },
    { id: "menu", label: "The entry in the agent menu" },
    { id: "computers", label: "All computers, three cannot take the agent" },
    { id: "loading", label: "The plan loads" },
    { id: "blocked", label: "Four things must finish first" },
    { id: "definition", label: "The other computer has a different agent" },
    { id: "copying", label: "The move copies, and can still be canceled" },
    { id: "starting", label: "The move is confirmed, and starts there" },
    { id: "failed", label: "The move failed, and the agent is back" },
    { id: "moved", label: "The agent moved" },
    { id: "no-answer", label: "The other computer did not answer yet" },
    { id: "restore", label: "Restore here, with the date of the copy" },
    { id: "moved-again", label: "The agent moved again, no restore" },
    { id: "prepared", label: "The copy arrived, but its source is lost" },
  ],
});

/** Where the agent is, as this computer knows it. */
type Place = "here" | "moving" | "moved" | "no-answer" | "lost" | "prepared";
type Overlay = MovePhase | "restore" | "elsewhere" | null;

interface Scene {
  place: Place;
  overlay?: Overlay;
  step?: number;
}

const SCENES: Record<string, Scene> = {
  plan: { place: "here", overlay: "plan" },
  menu: { place: "here" },
  computers: { place: "here", overlay: "plan" },
  loading: { place: "here", overlay: "loading" },
  blocked: { place: "here", overlay: "blocked" },
  definition: { place: "here", overlay: "definition" },
  copying: { place: "moving", overlay: "progress", step: 1 },
  starting: { place: "moving", overlay: "progress", step: 3 },
  failed: { place: "here", overlay: "failed", step: 1 },
  moved: { place: "moved" },
  "no-answer": { place: "no-answer" },
  restore: { place: "lost", overlay: "restore" },
  "moved-again": { place: "lost", overlay: "elsewhere" },
  prepared: { place: "prepared" },
};

/** The agent moved on to this computer before the first one asked for it again. */
const THIRD = "devbox";
const STEP_MS = 1100;

interface Row {
  title: string;
  line?: string;
  action: string;
  onAction: () => void;
  busy?: boolean;
  attention?: boolean;
}

/** One sentence and one action for each place, said the same way in the conversation and the panel. */
function rowOf(
  place: Place,
  t: MoveCopy,
  target: string,
  asking: boolean,
  on: { show: () => void; open: () => void; ask: () => void; restore: () => void }
): Row | null {
  switch (place) {
    case "moving":
      return { title: t.movingRow(target), action: t.show, onAction: on.show, busy: true };
    case "moved":
      return { title: t.moved(target), line: t.movedLine, action: t.openThere, onAction: on.open };
    case "no-answer":
      return {
        title: t.stopped,
        line: t.noAnswer(target),
        action: asking ? t.asking : t.tryAgain,
        onAction: on.ask,
        busy: asking,
        attention: !asking,
      };
    case "lost":
      return {
        title: t.moved(target),
        line: t.lostLine(target),
        action: t.restore,
        onAction: on.restore,
      };
    case "prepared":
      return {
        title: t.prepared,
        line: t.preparedLine(HERE.name),
        action: t.restore,
        onAction: on.restore,
        attention: true,
      };
    default:
      return null;
  }
}

function MoveRow({ row }: { row: Row }) {
  return (
    <div className="mx-auto w-full max-w-3xl px-3 pt-2 pb-4 sm:px-6 sm:pb-5">
      <Alert
        className="flex flex-wrap items-center gap-x-3 gap-y-2.5 px-4 py-3.5 sm:flex-nowrap"
        role="status"
        variant="neutral"
      >
        {row.busy ? (
          <Spinner className="size-4 shrink-0" />
        ) : row.attention ? (
          <span className="shrink-0 text-warning">
            <TriangleAlert aria-hidden="true" className="size-4" />
          </span>
        ) : (
          <ArrowRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        )}
        <span className="flex min-w-0 flex-1 flex-col gap-0.5 text-small-body">
          <span className="text-pretty text-fg">{row.title}</span>
          {row.line ? <span className="text-pretty text-muted-foreground">{row.line}</span> : null}
        </span>
        <Button
          className="max-sm:ms-auto"
          disabled={row.busy && row.attention === false}
          onClick={row.onAction}
          size="sm"
          type="button"
          variant={row.busy ? "secondary" : "primary"}
        >
          {row.action}
        </Button>
      </Alert>
    </div>
  );
}

function useMove(state: string) {
  const scene = SCENES[state] ?? SCENES.plan!;
  const [place, setPlace] = useState<Place>(scene.place);
  const [overlay, setOverlay] = useState<Overlay>(scene.overlay ?? null);
  const [step, setStep] = useState(scene.step ?? 0);
  const [target, setTarget] = useState(STUDIO);
  /** Only a move that starts in the prototype runs to its end. The states stay still. */
  const [live, setLive] = useState(false);
  const [asking, setAsking] = useState(false);

  useEffect(() => {
    if (!live) return;
    const timer = window.setTimeout(() => {
      if (step < 3) {
        setStep(step + 1);
        return;
      }
      setLive(false);
      setPlace("moved");
      setOverlay(null);
    }, STEP_MS);
    return () => window.clearTimeout(timer);
  }, [live, step]);

  useEffect(() => {
    if (!asking) return;
    const timer = window.setTimeout(() => {
      setAsking(false);
      setPlace("moved");
    }, STEP_MS);
    return () => window.clearTimeout(timer);
  }, [asking]);

  const start = () => {
    setStep(0);
    setLive(true);
    setPlace("moving");
    setOverlay("progress");
  };
  const stop = () => {
    setLive(false);
    setPlace("here");
    setOverlay(null);
  };
  return {
    place,
    overlay,
    step,
    target,
    asking,
    setOverlay,
    setTarget,
    setPlace,
    setAsking,
    start,
    stop,
  };
}

function Screen({ state }: { state: string }) {
  const t = useDraftCopy(MOVE_COPY);
  const panel = useDraftCopy(COMPANION_COPY);
  const talk = useDraftCopy(TALK);
  const day = useDraftCopy(DAY);
  const narrow = useMediaQuery("(max-width: 959.98px)");
  const [open, setOpen] = useState(!narrow);
  const move = useMove(state);
  const { place, overlay, target } = move;
  const row = rowOf(place, t, place === "prepared" ? HERE.name : target, move.asking, {
    show: () => move.setOverlay("progress"),
    open: () => undefined,
    ask: () => move.setAsking(true),
    restore: () => move.setOverlay(state === "moved-again" ? "elsewhere" : "restore"),
  });
  const notice: MoveNotice | undefined = row
    ? {
        title: place === "moving" ? t.moving(target) : row.title,
        body:
          place === "moving"
            ? panel.movingBody
            : place === "moved"
              ? `${panel.movedBody} ${t.movedLine}`
              : (row.line ?? ""),
        action: row.action,
        onAction: row.onAction,
        busy: row.busy,
        attention: row.attention,
        badge: place === "no-answer" || place === "prepared" ? t.stoppedBadge : undefined,
      }
    : undefined;
  const face = place === "here" ? "needs-you" : place === "moving" ? "idle" : "paused";
  const glyph = (
    <AgentAvatar
      appearance={ASSISTANT.appearance}
      label={ASSISTANT.label}
      quietIdle
      size={20}
      state={face}
    />
  );
  const close = () => move.setOverlay(null);

  useEffect(() => {
    if (state !== "computers") return;
    const timer = window.setTimeout(() => {
      document
        .querySelector('[data-testid="session-move-unavailable-toggle"]')
        ?.scrollIntoView({ block: "start" });
    }, 120);
    return () => window.clearTimeout(timer);
  }, [state]);
  return (
    <SessionsWindow
      activeTabId="main"
      hideViewToggle={narrow}
      overlay={
        overlay === "restore" ? (
          <RestoreDialog
            onClose={close}
            onRestore={() => {
              close();
              move.setPlace("here");
            }}
            other={place === "prepared" ? HERE.name : target}
            ownWork={place !== "prepared"}
          />
        ) : overlay === "elsewhere" ? (
          <ElsewhereDialog onClose={close} other={target} place={THIRD} />
        ) : overlay ? (
          <MoveDialog
            onCancelMove={move.stop}
            onCheckAgain={() => move.setOverlay("plan")}
            onClose={close}
            onMove={move.start}
            onTarget={move.setTarget}
            phase={overlay}
            pickerOpen={state === "computers"}
            step={move.step}
            target={target}
          />
        ) : null
      }
      project={PROJECT}
      rail={{ groups: railGroups(face), extraSessions: SESSIONS }}
      railClosed={narrow}
      tabs={[
        { id: "main", title: ASSISTANT.label, glyph, pending: place === "here" ? 1 : 0 },
        { id: "coupon", title: SESSIONS.coupon?.name },
      ]}
      title={ASSISTANT.label}
      topbar={{
        glyph,
        glyphPresentation: "state",
        crumb: ASSISTANT.label,
        status: narrow ? undefined : <Pill size="sm">Always-on</Pill>,
        actions: (
          <>
            <Button
              aria-label="Assistant panel"
              aria-pressed={open}
              onClick={() => setOpen(!open)}
              size="icon-sm"
              type="button"
              variant="quiet"
            >
              <PanelRight aria-hidden="true" className={open ? "text-brand" : undefined} />
            </Button>
            {place === "here" ? (
              <AgentMenu initialOpen={state === "menu"} onMove={() => move.setOverlay("plan")} />
            ) : null}
          </>
        ),
      }}
    >
      <RightRegion
        maxSize="60%"
        minSizePx={360}
        onPanelOpenChange={setOpen}
        panel={
          <CompanionPanel
            mode={place === "here" ? "today" : place === "moving" ? "moving" : "moved"}
            move={notice}
            onClose={() => setOpen(false)}
          />
        }
        panelOpen={open}
        panelSize="38%"
        panelTitle="Assistant"
      >
        <TranscriptColumn>
          <DayCard day={day} />
          <UserTurn>{talk.ask}</UserTurn>
          <AgentTurn>{talk.answer}</AgentTurn>
        </TranscriptColumn>
        {row ? <MoveRow row={row} /> : <DraftComposer placeholder={panel.composer} />}
      </RightRegion>
    </SessionsWindow>
  );
}

export default function MoveAgentDraft({ state }: PrototypeProps) {
  return (
    <DraftLanguage>
      <Screen key={state} state={state} />
    </DraftLanguage>
  );
}
