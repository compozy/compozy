import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { ArrowRight, CalendarClock, PanelRight } from "@compozy/ui/icons";
import { useEffect, useRef, useState, type ReactNode } from "react";

import { Alert, Button, Marker, Pill, Spinner } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { DraftStopAction, SessionsWindow } from "../always-on-agents-shared/session-frame";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
} from "../always-on-agents-shared/transcript";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { COMPANION_COPY } from "../always-on-parity-shared/companion-copy";
import type { PanelMode } from "../always-on-parity-shared/companion-data";
import { CompanionPanel } from "../always-on-parity-shared/companion-panel";
import { TALK } from "../always-on-parity-shared/conversation";
import { busyDay, DAY, incompleteDay } from "../always-on-parity-shared/day";
import { DayCard } from "../always-on-parity-shared/day-card";
import { DAY_CARD_ID } from "../always-on-parity-shared/day-card-id";
import { LinkedGoalStrip, type GoalPhase } from "../always-on-parity-shared/goal-strip";
import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { DraftLanguage } from "../always-on-parity-shared/locale";
import { ASSISTANT, PROJECT, railGroups, SESSIONS } from "../always-on-parity-shared/world";
import { RightRegion } from "../swarm-shared/right-region";

export const meta = definePrototype({
  title: "Companion panel",
  spec: "always-on-parity",
  surface: "Companion panel and day card (S26, S30)",
  route: "/sessions/sess-main-assistant",
  states: [
    { id: "today", label: "The day card, with one new item" },
    { id: "answers", label: "Answers that did not close a wait" },
    { id: "add-follow-up", label: "Add a follow-up and choose what closes it" },
    { id: "incomplete", label: "A tool did not answer in the last check" },
    { id: "notice-limit", label: "All notices of the day are used" },
    { id: "pace", label: "Slower, because two proposals had no answer" },
    { id: "goal", label: "A goal and its team at work" },
    { id: "goal-starting", label: "A goal starts" },
    { id: "goal-approval", label: "A goal needs approval" },
    { id: "daily-limit", label: "Daily limit reached" },
    { id: "moving", label: "The agent moves to another computer" },
    { id: "moved", label: "The agent moved, this copy is read-only" },
    { id: "empty", label: "First day, nothing ran yet" },
    { id: "loading", label: "Loading" },
  ],
});

/** On a phone the panel covers the conversation, so these states start with the conversation. */
const TALK_FIRST = new Set(["goal", "goal-starting", "goal-approval", "moving", "moved", "empty"]);

const PANEL: Record<string, PanelMode> = {
  today: "today",
  answers: "answers",
  "add-follow-up": "add",
  incomplete: "incomplete",
  "notice-limit": "limit-notices",
  pace: "pace",
  goal: "team",
  "goal-starting": "today",
  "goal-approval": "team-approval",
  "daily-limit": "daily-limit",
  moving: "moving",
  moved: "moved",
  empty: "empty",
  loading: "loading",
};

const GOAL: Record<string, GoalPhase> = {
  goal: "working",
  "goal-starting": "starting",
  "goal-approval": "approval",
  "daily-limit": "paused",
};

function goToCard() {
  document.getElementById(DAY_CARD_ID)?.scrollIntoView({ behavior: "smooth", block: "start" });
}

function CardUpdatedLine() {
  const t = useDraftCopy(COMPANION_COPY);
  return (
    <Marker icon={<CalendarClock />}>
      {t.cardUpdated} · <b>{t.cardNew}</b>{" "}
      <Button className="h-auto px-1" onClick={goToCard} size="xs" type="button" variant="link">
        {t.openCard}
      </Button>
    </Marker>
  );
}

/** States about something said after the card open at the end of the conversation. */
const AT_END = new Set([
  "answers",
  "goal",
  "goal-starting",
  "goal-approval",
  "daily-limit",
  "moved",
]);

function Transcript({ state }: { state: string }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const column = host.current?.firstElementChild;
    if (column && AT_END.has(state)) column.scrollTop = column.scrollHeight;
  }, [state]);
  return (
    <div className="flex min-h-0 flex-1 flex-col" ref={host}>
      <TranscriptColumn>
        <Conversation state={state} />
      </TranscriptColumn>
    </div>
  );
}

function Conversation({ state }: { state: string }) {
  const talk = useDraftCopy(TALK);
  const day = useDraftCopy({
    en:
      state === "incomplete"
        ? incompleteDay("en")
        : state === "notice-limit"
          ? busyDay("en")
          : DAY.en,
    "pt-BR":
      state === "incomplete"
        ? incompleteDay("pt-BR")
        : state === "notice-limit"
          ? busyDay("pt-BR")
          : DAY["pt-BR"],
  });
  if (state === "empty") {
    return (
      <>
        <UserTurn>{talk.hello}</UserTurn>
        <AgentTurn>{talk.helloAnswer}</AgentTurn>
      </>
    );
  }
  const goal = state in GOAL;
  return (
    <>
      <DayCard day={day} incomplete={state === "incomplete"} />
      <UserTurn>{goal ? talk.goal : talk.ask}</UserTurn>
      <AgentTurn>{goal ? talk.goalAnswer : talk.answer}</AgentTurn>
      {state === "incomplete" || state === "goal-starting" ? null : <CardUpdatedLine />}
    </>
  );
}

function ComposerSlot({ state }: { state: string }) {
  const t = useDraftCopy(COMPANION_COPY);
  if (state !== "moving" && state !== "moved") {
    return <DraftComposer placeholder={t.composer} />;
  }
  const moving = state === "moving";
  return (
    <div className="mx-auto w-full max-w-3xl px-6 pt-2 pb-5">
      <Alert className="flex items-center gap-3 px-4 py-3.5" role="status" variant="neutral">
        {moving ? (
          <Spinner className="size-4 shrink-0" />
        ) : (
          <ArrowRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        )}
        <span className="min-w-0 flex-1 text-small-body text-fg">
          {moving ? t.movingComposer : t.movedTitle}
        </span>
        <Button size="sm" type="button" variant={moving ? "secondary" : "primary"}>
          {moving ? t.preview : t.openThere}
        </Button>
      </Alert>
    </div>
  );
}

function PanelSwitch({ open, onToggle }: { open: boolean; onToggle: () => void }) {
  return (
    <Button
      aria-label="Assistant panel"
      aria-pressed={open}
      onClick={onToggle}
      size="icon-sm"
      type="button"
      variant="quiet"
    >
      <PanelRight aria-hidden="true" className={open ? "text-brand" : undefined} />
    </Button>
  );
}

function Screen({ state }: { state: string }) {
  const narrow = useMediaQuery("(max-width: 959.98px)");
  const [open, setOpen] = useState(!narrow || !TALK_FIRST.has(state));
  const working = state === "goal" || state === "goal-starting";
  const needs = !["empty", "loading", "moving", "moved", "daily-limit"].includes(state);
  const face = state === "daily-limit" ? "paused" : needs ? "needs-you" : "idle";
  const glyph: ReactNode = (
    <AgentAvatar
      appearance={ASSISTANT.appearance}
      label={ASSISTANT.label}
      quietIdle
      size={20}
      state={face}
    />
  );
  return (
    <SessionsWindow
      project={PROJECT}
      rail={{ groups: railGroups(face), extraSessions: SESSIONS }}
      hideViewToggle={narrow}
      railClosed={narrow}
      activeTabId="main"
      tabs={[
        { id: "main", title: ASSISTANT.label, glyph, pending: needs ? 1 : 0 },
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
            {working ? <DraftStopAction /> : null}
            <PanelSwitch onToggle={() => setOpen(!open)} open={open} />
          </>
        ),
      }}
    >
      <RightRegion
        maxSize="60%"
        minSizePx={360}
        onPanelOpenChange={setOpen}
        panel={<CompanionPanel mode={PANEL[state] ?? "today"} onClose={() => setOpen(false)} />}
        panelOpen={open}
        panelSize="38%"
        panelTitle="Assistant"
      >
        {GOAL[state] ? (
          <LinkedGoalStrip initial={GOAL[state]} limited={state === "daily-limit"} />
        ) : null}
        <Transcript state={state} />
        <ComposerSlot state={state} />
      </RightRegion>
    </SessionsWindow>
  );
}

export default function CompanionPanelDraft({ state }: PrototypeProps) {
  return (
    <DraftLanguage>
      <Screen key={state} state={state} />
    </DraftLanguage>
  );
}
