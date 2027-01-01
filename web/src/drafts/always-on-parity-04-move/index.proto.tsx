import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { PanelRight } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Pill } from "@compozy/ui";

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
import type { MoveNotice } from "../always-on-parity-shared/companion-data";
import { CompanionPanel } from "../always-on-parity-shared/companion-panel";
import { TALK } from "../always-on-parity-shared/conversation";
import { DAY } from "../always-on-parity-shared/day";
import { DayCard } from "../always-on-parity-shared/day-card";
import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { DraftLanguage } from "../always-on-parity-shared/locale";
import { ASSISTANT, PROJECT, railGroups, SESSIONS } from "../always-on-parity-shared/world";
import { RightRegion } from "../swarm-shared/right-region";
import { AgentMenu } from "./agent-menu";
import { HERE } from "./computers";
import { MOVE_COPY, type MoveCopy } from "./copy";
import { useMove, type Move } from "./hooks/use-move";
import { MoveOverlay } from "./move-overlay";
import { MoveRow } from "./move-row";
import { REFUSED, type Place } from "./move-scenes";
import { rowOf, type MoveRowContent } from "./row-content";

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
    { id: "unfinished", label: "Another move is not finished, no restore" },
  ],
});

/** The face and the panel while the agent is here or moves. Every other place shows it as away. */
const FACE = { here: "needs-you", moving: "idle" } as const;
const PANEL = { here: "today", moving: "moving" } as const;

const isStopped = (place: Place) => place === "no-answer" || place === "prepared";

/** The same place as the panel says it. */
function noticeOf(
  place: Place,
  row: MoveRowContent | null,
  t: MoveCopy,
  panel: { movingBody: string; movedBody: string }
): MoveNotice | undefined {
  if (!row) return undefined;
  if (isStopped(place)) {
    return { line: t.stoppedLine, attention: row.attention, badge: t.stoppedBadge };
  }
  return {
    line: place === "moving" ? panel.movingBody : panel.movedBody,
    attention: row.attention,
  };
}

function TopbarActions({
  open,
  onOpen,
  move,
  menuOpen,
}: {
  open: boolean;
  onOpen: (open: boolean) => void;
  move: Move;
  menuOpen: boolean;
}) {
  return (
    <>
      <Button
        aria-label="Assistant panel"
        aria-pressed={open}
        onClick={() => onOpen(!open)}
        size="icon-sm"
        type="button"
        variant="quiet"
      >
        <PanelRight aria-hidden="true" className={open ? "text-brand" : undefined} />
      </Button>
      {move.place === "here" ? (
        <AgentMenu initialOpen={menuOpen} onMove={() => move.setOverlay("plan")} />
      ) : null}
    </>
  );
}

function Conversation() {
  const talk = useDraftCopy(TALK);
  const day = useDraftCopy(DAY);
  return (
    <TranscriptColumn>
      <DayCard day={day} />
      <UserTurn>{talk.ask}</UserTurn>
      <AgentTurn>{talk.answer}</AgentTurn>
    </TranscriptColumn>
  );
}

function Screen({ state }: { state: string }) {
  const t = useDraftCopy(MOVE_COPY);
  const panel = useDraftCopy(COMPANION_COPY);
  const narrow = useMediaQuery("(max-width: 959.98px)");
  const [open, setOpen] = useState(!narrow);
  const move = useMove(state);
  const { place, target } = move;
  const row = rowOf(place, t, place === "prepared" ? HERE.name : target, move.asking, {
    show: () => move.setOverlay("progress"),
    open: () => undefined,
    ask: () => move.setAsking(true),
    restore: () => move.setOverlay(REFUSED[state] ?? "restore"),
  });
  const face = place === "here" || place === "moving" ? FACE[place] : "paused";
  const glyph = (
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
      activeTabId="main"
      hideViewToggle={narrow}
      overlay={<MoveOverlay move={move} pickerOpen={state === "computers"} />}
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
          <TopbarActions menuOpen={state === "menu"} move={move} onOpen={setOpen} open={open} />
        ),
      }}
    >
      <RightRegion
        maxSize="60%"
        minSizePx={360}
        onPanelOpenChange={setOpen}
        panel={
          <CompanionPanel
            mode={place === "here" || place === "moving" ? PANEL[place] : "moved"}
            move={noticeOf(place, row, t, panel)}
            onClose={() => setOpen(false)}
          />
        }
        panelOpen={open}
        panelSize="38%"
        panelTitle="Assistant"
      >
        <Conversation />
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
