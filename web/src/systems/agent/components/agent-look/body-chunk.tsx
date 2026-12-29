/**
 * Everything of the chooser that draws or names a body. This module has its own chunk, because the
 * bodies are large and only the map and the chooser show them: import it only from `body-lazy.tsx`.
 */
import type { AgentAvatarAppearance } from "@compozy/client-core/identity";
import * as m from "@compozy/i18n/messages/agent_looks";
import { useLocale } from "@compozy/i18n/react";
import {
  BODIES,
  BodyFigure,
  bodyForName,
  bodyGroupName,
  bodyName,
  bodyOf,
  type AgentLight,
  type BodyDefinition,
  type BodyGroup,
  type BodyId,
  type BodyPose,
} from "@compozy/ui/agent-bodies";
import { useRef, useState } from "react";

import { profileSpriteUrl } from "@/systems/profiles";

import { bodyIn, withBody } from "../../lib/agent-look-model";
import { ColorStep } from "./color-step";
import { GroupStep } from "./group-step";
import { LookStep } from "./look-step";
import { PickGrid } from "./pick-grid";

const FIGURE = 88;
const SMALL_FIGURE = 38;
/** The figures that fit in the cell of a group. */
const SAMPLES = { wide: 4, phone: 2 };
const GROUPS = ["outfits", "rides", "odd"] as const satisfies readonly BodyGroup[];

const groupOf = (body: BodyDefinition) => body.id.split("/")[0] as BodyGroup;
const bodiesOf = (group: BodyGroup) => BODIES.filter(one => groupOf(one) === group);

/** An agent that never chose a body wears the one that its name gives. */
function wornBody(appearance: AgentAvatarAppearance, name: string): BodyDefinition {
  return appearance.body ? bodyOf(appearance.body.id) : bodyForName(name);
}

export interface AgentFigureProps {
  appearance: AgentAvatarAppearance;
  /** The slug. It gives the body when the agent has none. */
  name: string;
  size: number;
  pose: BodyPose;
  light: AgentLight;
  still: boolean;
}

export function AgentFigure({ appearance, name, ...figure }: AgentFigureProps) {
  return (
    <BodyFigure
      {...figure}
      body={wornBody(appearance, name)}
      color={appearance.body?.color}
      look={appearance}
      spriteUrl={profileSpriteUrl}
    />
  );
}

export function BodyWord({ appearance, name }: Pick<AgentFigureProps, "appearance" | "name">) {
  const locale = useLocale();
  const word = bodyName(wornBody(appearance, name).id, locale);
  return <>{word ?? m.agent_looks_chooser_body({}, { locale })}</>;
}

export interface BodyPartProps {
  appearance: AgentAvatarAppearance;
  name: string;
  onChange: (next: AgentAvatarAppearance) => void;
  phone: boolean;
}

/** The body: group, then body, then color. Each body carries the head of now. */
export function BodyPart({ appearance, name, onChange, phone }: BodyPartProps) {
  const locale = useLocale();
  const [over, setOver] = useState<string | null>(null);
  /** The last body of each group, so a visit to another group loses nothing. */
  const last = useRef<Partial<Record<BodyGroup, BodyId>>>({});
  const now = wornBody(appearance, name);
  const group = groupOf(now);
  const bodies = bodiesOf(group);
  const color = appearance.body?.color;
  const title = m.agent_looks_chooser_body({}, { locale });
  const nameOf = (id: string) => bodyName(id, locale) ?? title;
  const wear = (id: BodyId) => {
    if (id !== now.id) onChange(withBody(appearance, bodyIn(id, color)));
  };
  return (
    <>
      <GroupStep
        className="grid-cols-3"
        groups={GROUPS.map(id => ({
          id,
          name: bodyGroupName(id, locale),
          pictures: bodiesOf(id)
            .slice(0, phone ? SAMPLES.phone : SAMPLES.wide)
            .map(one => (
              <BodyFigure
                body={one}
                key={one.id}
                look={appearance}
                pose="wait"
                size={SMALL_FIGURE}
                spriteUrl={profileSpriteUrl}
                still
              />
            )),
        }))}
        onPick={next => {
          if (next === group) return;
          last.current[group] = now.id;
          const first = last.current[next] ?? bodiesOf(next)[0]?.id;
          if (first) wear(first);
        }}
        title={m.agent_looks_chooser_group({}, { locale })}
        value={group}
      />
      <LookStep
        count={m.agent_looks_chooser_bodies_count(
          { count: bodies.length.toLocaleString(locale) },
          { locale }
        )}
        title={title}
        value={nameOf(bodies.find(one => one.id === over)?.id ?? now.id)}
      >
        <PickGrid
          cellClassName="h-26"
          className="grid-cols-3 sm:grid-cols-6 sm:gap-y-1.5"
          label={title}
          onHover={setOver}
          onPick={id => wear(id as BodyId)}
          picks={bodies.map(one => ({
            id: one.id,
            name: nameOf(one.id),
            picture: (
              <BodyFigure
                body={one}
                color={color}
                look={appearance}
                pose="wait"
                size={FIGURE}
                spriteUrl={profileSpriteUrl}
                still
              />
            ),
          }))}
          selected={now.id}
        />
      </LookStep>
      <ColorStep
        color={color}
        onColor={next => {
          if (next !== color) onChange(withBody(appearance, bodyIn(now.id, next)));
        }}
      />
    </>
  );
}
