/** The preview: the whole figure in its state, the states, and the head as the lists show it. */
import { cn } from "@compozy/ui";

import type { AgentAvatarState } from "@compozy/client-core/identity";

import { BodyFigure } from "../bodies/figure";
import { bodyOf } from "../bodies/library";
import type { BodyLook } from "../bodies/contract";
import type { AgentLook, HeadMood } from "../contract";
import { LookAvatar } from "../library/avatar";
import { bodyName, nameOf } from "./model";
import { CELL, CELL_ON } from "./cell";
import "./chooser.css";
import { MOODS } from "./moods";

const LIST_SIZES = [24, 20, 16] as const;
const FIGURE = { wide: 236, phone: 116 };
const SMALL_FIGURE = 46;

function Moods({
  look,
  body,
  mood,
  onMood,
}: {
  look: AgentLook;
  body: BodyLook;
  mood: HeadMood;
  onMood: (next: HeadMood) => void;
}) {
  return (
    <div aria-label="States" className="grid w-full grid-cols-5 gap-1" role="group">
      {MOODS.map(one => (
        <button
          aria-label={one.word}
          aria-pressed={one.mood === mood}
          className={cn(CELL, "h-14", one.mood === mood && CELL_ON)}
          key={one.mood}
          onClick={() => onMood(one.mood)}
          title={one.word}
          type="button"
        >
          <BodyFigure
            body={bodyOf(body.body)}
            color={body.color}
            light={one.light}
            look={look}
            pose={one.pose}
            size={SMALL_FIGURE}
            still
          />
        </button>
      ))}
    </div>
  );
}

function InLists({
  look,
  label,
  state,
}: {
  look: AgentLook;
  label: string;
  state: AgentAvatarState;
}) {
  return (
    <span aria-hidden="true" className="flex items-center gap-2.5">
      {LIST_SIZES.map(size => (
        <LookAvatar
          key={size}
          label={label}
          look={look}
          quietIdle
          size={size}
          state={state}
          surfaceClassName="ring-sunken"
        />
      ))}
    </span>
  );
}

export interface PreviewProps {
  look: AgentLook;
  body: BodyLook;
  /** The name of the agent. */
  label: string;
  mood: HeadMood;
  onMood: (next: HeadMood) => void;
  /** Changes with each random pick, so the figure turns again. */
  roll: number;
  phone: boolean;
}

export function Preview({ look, body, label, mood, onMood, roll, phone }: PreviewProps) {
  const now = MOODS.find(one => one.mood === mood) ?? MOODS[0]!;
  const figure = (
    <span className={cn("block shrink-0", roll > 0 && "avatar-roll")} key={roll}>
      <BodyFigure
        body={bodyOf(body.body)}
        color={body.color}
        light={now.light}
        look={look}
        pose={now.pose}
        size={phone ? FIGURE.phone : FIGURE.wide}
      />
    </span>
  );
  const words = (
    <div className={cn("min-w-0 max-w-full", !phone && "text-center")}>
      <p className="truncate text-heading font-medium text-fg-strong">
        {`${nameOf(look)} · ${bodyName(body)}`}
      </p>
      <p aria-live="polite" className="truncate text-small-body text-muted-foreground">
        {now.word}
      </p>
    </div>
  );
  const moods = <Moods body={body} look={look} mood={mood} onMood={onMood} />;
  if (phone) {
    return (
      <div className="flex flex-col gap-1 bg-sunken px-4 pt-2 pb-2">
        <div className="flex min-w-0 items-center gap-3">
          {figure}
          <div className="flex min-w-0 flex-1 flex-col gap-2">
            {words}
            <InLists label={label} look={look} state={now.state} />
          </div>
        </div>
        {moods}
      </div>
    );
  }
  return (
    <div className="flex min-h-0 flex-col items-center gap-4 overflow-x-hidden overflow-y-auto border-r border-line bg-sunken p-5">
      <div className="flex max-w-full flex-col items-center gap-2">
        {figure}
        {words}
      </div>
      {moods}
      <div className="mt-auto flex w-full items-center justify-between gap-2 border-t border-line pt-4">
        <span className="text-meta text-muted-foreground">In lists</span>
        <InLists label={label} look={look} state={now.state} />
      </div>
    </div>
  );
}
