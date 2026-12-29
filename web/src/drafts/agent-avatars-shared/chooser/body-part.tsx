/** The body: group, then body, then color. Each body carries the head of now. */
import { useState } from "react";

import { BodyFigure } from "../bodies/figure";
import { bodyOf } from "../bodies/library";
import type { BodyGroup, BodyId, BodyLook } from "../bodies/contract";
import type { AgentLook } from "../contract";
import { ColorStep } from "./color-step";
import { GroupStep } from "./group-step";
import { GROUPS, GROUP_NAME, bodiesOf, groupOf } from "./model";
import { PickGrid } from "./pick-grid";
import { Step } from "./step";

const FIGURE = 88;
const SMALL_FIGURE = 38;
/** The figures that fit in the cell of a group. */
const SAMPLES = { wide: 4, phone: 2 };

export interface BodyPartProps {
  look: AgentLook;
  body: BodyLook;
  onBody: (next: BodyLook) => void;
  phone: boolean;
}

export function BodyPart({ look, body, onBody, phone }: BodyPartProps) {
  const [over, setOver] = useState<string | null>(null);
  /** The last body of each group, so a visit to another group loses nothing. */
  const [last, setLast] = useState<Partial<Record<BodyGroup, BodyId>>>({});
  const group = groupOf(body);
  const bodies = bodiesOf(group);
  const { color } = body;
  return (
    <>
      <GroupStep
        className="grid-cols-3"
        groups={GROUPS.map(id => ({
          id,
          name: GROUP_NAME[id],
          pictures: bodiesOf(id)
            .slice(0, phone ? SAMPLES.phone : SAMPLES.wide)
            .map(one => (
              <BodyFigure
                body={one}
                key={one.id}
                look={look}
                pose="wait"
                size={SMALL_FIGURE}
                still
              />
            )),
        }))}
        onPick={next => {
          if (next === group) return;
          setLast({ ...last, [group]: body.body });
          const first = last[next] ?? bodiesOf(next)[0]?.id;
          if (first) onBody({ ...body, body: first });
        }}
        title="Group"
        value={group}
      />
      <Step
        count={`${bodies.length} bodies`}
        title="Body"
        value={(bodies.find(one => one.id === over) ?? bodyOf(body.body)).name}
      >
        <PickGrid
          cellClassName="h-26"
          className="grid-cols-3 sm:grid-cols-6 sm:gap-y-1.5"
          label="Body"
          onHover={setOver}
          onPick={id => onBody({ ...body, body: id as BodyId })}
          picks={bodies.map(one => ({
            id: one.id,
            name: one.name,
            picture: (
              <BodyFigure body={one} color={color} look={look} pose="wait" size={FIGURE} still />
            ),
          }))}
          selected={body.body}
        />
      </Step>
      <ColorStep color={color} onColor={next => onBody({ ...body, color: next })} />
    </>
  );
}
