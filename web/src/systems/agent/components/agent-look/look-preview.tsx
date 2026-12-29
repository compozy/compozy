/** The preview: the whole agent in one pose, all its poses, and the head as the lists show it. */
import type { AgentAvatarAppearance, AgentAvatarState } from "@compozy/client-core/identity";
import * as m from "@compozy/i18n/messages/agent_looks";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";

import { AgentMark } from "../agent-mark";
import { ArrowGroup } from "./arrow-group";
import { LazyBodyWord } from "./body-lazy";
import { CELL, CELL_ON, tabStop } from "./cell";
import { LookFigure } from "./look-figure";
import { HEAD_POSES, LOOK_POSES, poseWord, type LookPose } from "./look-poses";
import "./look-preview.css";
import { headName } from "./look-words";

const LIST_SIZES = [24, 20, 16] as const;
const FIGURE = { wide: 236, phone: 116 };
const SMALL_FIGURE = { wide: 60, phone: 46 };

export interface LookPreviewProps {
  appearance: AgentAvatarAppearance;
  /** The slug of the agent. */
  name: string;
  /** Its name on the screen. */
  label: string;
  alwaysOn: boolean;
  /** Changes with each random look, so the figure turns again. */
  roll: number;
  phone: boolean;
  pose: LookPose["pose"];
  onPose: (next: LookPose["pose"]) => void;
}

type LookOnShow = Pick<LookPreviewProps, "appearance" | "name" | "alwaysOn" | "phone">;

function Poses({
  now,
  onPose,
  phone,
  ...look
}: LookOnShow & { now: LookPose; onPose: LookPreviewProps["onPose"] }) {
  const locale = useLocale();
  const poses = look.alwaysOn ? LOOK_POSES : HEAD_POSES;
  return (
    <ArrowGroup
      aria-label={m.agent_looks_chooser_states({}, { locale })}
      className={cn(
        "grid w-full gap-1",
        !look.alwaysOn ? "grid-cols-5" : phone ? "grid-cols-6" : "grid-cols-3"
      )}
    >
      {poses.map(one => {
        const word = poseWord(one, locale);
        return (
          <button
            aria-label={word}
            aria-pressed={one === now}
            className={cn(CELL, look.alwaysOn && !phone ? "h-17" : "h-14", one === now && CELL_ON)}
            key={one.pose}
            onClick={() => onPose(one.pose)}
            tabIndex={tabStop(one === now)}
            title={word}
            type="button"
          >
            <LookFigure
              {...look}
              pose={one}
              size={look.alwaysOn && !phone ? SMALL_FIGURE.wide : SMALL_FIGURE.phone}
              still
            />
          </button>
        );
      })}
    </ArrowGroup>
  );
}

function InLists({
  appearance,
  label,
  state,
}: Pick<LookPreviewProps, "appearance" | "label"> & { state: AgentAvatarState }) {
  return (
    <span aria-hidden="true" className="flex items-center gap-2.5">
      {LIST_SIZES.map(size => (
        <AgentMark
          appearance={appearance}
          key={size}
          label={label}
          quietIdle
          size={size}
          state={state}
          surfaceClassName="ring-sunken"
        />
      ))}
    </span>
  );
}

export function LookPreview({ label, roll, pose, onPose, ...look }: LookPreviewProps) {
  const locale = useLocale();
  const { appearance, name, alwaysOn, phone } = look;
  const now = LOOK_POSES.find(one => one.pose === pose) ?? LOOK_POSES[0]!;
  const figure = (
    <span className={cn("block shrink-0", roll > 0 && "agent-look-roll")} key={roll}>
      <LookFigure
        alwaysOn={alwaysOn}
        appearance={appearance}
        name={name}
        pose={now}
        size={phone ? FIGURE.phone : FIGURE.wide}
      />
    </span>
  );
  const words = (
    <div className={cn("max-w-full min-w-0", !phone && "text-center")}>
      <p className="truncate text-heading font-medium text-fg-strong">
        {headName(appearance, locale)}
        {alwaysOn ? (
          <>
            {" · "}
            <LazyBodyWord appearance={appearance} name={name} />
          </>
        ) : null}
      </p>
      <p aria-live="polite" className="truncate text-small-body text-muted-foreground">
        {poseWord(now, locale)}
      </p>
    </div>
  );
  const poses = <Poses {...look} now={now} onPose={onPose} />;
  const lists = <InLists appearance={appearance} label={label} state={now.state} />;
  if (phone) {
    return (
      <div className="flex flex-col gap-1 bg-sunken px-4 pt-2 pb-2">
        <div className="flex min-w-0 items-center gap-3">
          {figure}
          <div className="flex min-w-0 flex-1 flex-col gap-2">
            {words}
            {lists}
          </div>
        </div>
        {poses}
      </div>
    );
  }
  return (
    <div className="flex min-h-0 flex-col items-center gap-4 overflow-x-hidden overflow-y-auto border-r border-line bg-sunken p-5">
      <div className="flex max-w-full flex-col items-center gap-2">
        {figure}
        {words}
      </div>
      {poses}
      <div className="mt-auto flex w-full items-center justify-between gap-2 border-t border-line pt-4">
        <span className="text-meta text-muted-foreground">
          {m.agent_looks_chooser_in_lists({}, { locale })}
        </span>
        {lists}
      </div>
    </div>
  );
}
