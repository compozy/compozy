/** All bodies of the library, each with one head, and then each body in its six poses. */
import { useState, type ReactNode } from "react";

import { PillGroup, cn } from "@compozy/ui";

import { BODIES, bodyOf } from "../agent-avatars-shared/bodies/library";
import { BodyFigure } from "../agent-avatars-shared/bodies/figure";
import type {
  BodyGroup,
  BodyDefinition,
  BodyId,
  BodyPose,
} from "../agent-avatars-shared/bodies/contract";
import { GROUPS, GROUP_NAME } from "../agent-avatars-shared/chooser/model";
import type { AgentLook, CharacterId } from "../agent-avatars-shared/contract";

const drawn = (character: CharacterId): AgentLook => ({ avatar: "character", character });

const HEADS: readonly AgentLook[] = (
  [
    "robots/bolt",
    "people/headphones",
    "monsters/jack",
    "animals/owl",
    "robots/visor",
    "people/top-bun",
    "animals/cat",
    "robots/pill",
    "monsters/fuzz",
    "animals/frog",
    "gadgets/telly",
    "gadgets/bulb",
    "animals/penguin",
    "people/beanie",
    "animals/octopus",
  ] as const
).map(drawn);

const POSES: readonly { pose: BodyPose; word: string }[] = [
  { pose: "wait", word: "Idle" },
  { pose: "work", word: "Working" },
  { pose: "ask", word: "Needs you" },
  { pose: "done", word: "Done" },
  { pose: "failed", word: "Failed" },
  { pose: "sleep", word: "Paused" },
];

/** One head on six bodies, then six heads on one body. */
const MIX_HEAD = drawn("animals/cat");
const MIX_BODIES: readonly BodyId[] = [
  "outfits/hoodie",
  "outfits/knight",
  "rides/saucer",
  "rides/duck",
  "odd/pot",
  "odd/ghost",
];
const MIX_BODY = "outfits/hero";
const MIX_HEADS: readonly AgentLook[] = [
  drawn("robots/bolt"),
  drawn("monsters/fuzz"),
  drawn("people/afro"),
  drawn("gadgets/bulb"),
  { avatar: "generated", seed: "general" },
  { avatar: "emoji", emoji: "🚀", color: "#4ea7fc" },
];

type Shown = BodyGroup | "all";
const ITEMS = [
  { value: "all" as const, label: "All" },
  ...GROUPS.map(group => ({ value: group, label: GROUP_NAME[group] })),
];

const headOf = (body: BodyDefinition) => HEADS[BODIES.indexOf(body) % HEADS.length]!;

function Block({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
  return (
    <section aria-label={title} className="flex flex-col gap-3">
      <h2 className="flex items-baseline gap-2 text-heading font-medium text-fg-strong">
        {title}
        {count === undefined ? null : (
          <span className="text-meta font-normal text-subtle">{count}</span>
        )}
      </h2>
      {children}
    </section>
  );
}

const CARD = "rounded-lg border border-line bg-card";
const SIX = "grid grid-cols-6 justify-items-center gap-y-3 max-[760px]:grid-cols-3";

function Mix() {
  return (
    <div className="grid grid-cols-2 gap-3 max-[1100px]:grid-cols-1">
      <div aria-label="One head" className={cn(CARD, SIX, "p-3")} role="group">
        {MIX_BODIES.map(id => (
          <BodyFigure body={bodyOf(id)} key={id} look={MIX_HEAD} pose="wait" size={104} still />
        ))}
      </div>
      <div aria-label="One body" className={cn(CARD, SIX, "p-3")} role="group">
        {MIX_HEADS.map((look, at) => (
          // Six heads, always in this order.
          // oxlint-disable-next-line react/no-array-index-key
          <BodyFigure body={bodyOf(MIX_BODY)} key={at} look={look} pose="wait" size={104} still />
        ))}
      </div>
    </div>
  );
}

export function BodiesSheet() {
  const [shown, setShown] = useState<Shown>("all");
  const bodies = BODIES.filter(body => shown === "all" || body.id.startsWith(`${shown}/`));
  return (
    <main className="relative h-dvh overflow-y-auto bg-canvas text-fg">
      <h1 className="sr-only">All bodies</h1>
      <div className="sticky top-0 z-10 border-b border-line bg-canvas px-6 py-3 max-[760px]:px-4">
        <PillGroup aria-label="Group" items={ITEMS} onChange={setShown} size="md" value={shown} />
      </div>
      <div className="flex flex-col gap-8 px-6 py-6 max-[760px]:px-4">
        <Block count={bodies.length} title="Bodies">
          <div className="grid grid-cols-[repeat(auto-fill,minmax(11.5rem,1fr))] gap-3 max-[760px]:grid-cols-2">
            {bodies.map(body => (
              <figure
                className={cn(CARD, "flex min-w-0 flex-col items-center gap-1 px-2 pt-2 pb-3")}
                key={body.id}
              >
                <BodyFigure body={body} look={headOf(body)} pose="wait" size={156} still />
                <figcaption className="text-small-body font-medium text-fg">{body.name}</figcaption>
              </figure>
            ))}
          </div>
        </Block>
        <Block title="One head, six bodies. One body, six heads.">
          <Mix />
        </Block>
        <Block title="Poses">
          <div className="grid grid-cols-2 gap-3 max-[1300px]:grid-cols-1">
            {bodies.map(body => (
              <article aria-label={body.name} className={cn(CARD, "p-3")} key={body.id}>
                <h3 className="px-1 pb-1 text-small-body font-medium text-fg-strong">
                  {body.name}
                </h3>
                <div className={SIX}>
                  {POSES.map(({ pose, word }) => (
                    <figure className="flex flex-col items-center" key={pose}>
                      <BodyFigure
                        body={body}
                        light={pose === "sleep" ? "off" : "on"}
                        look={headOf(body)}
                        pose={pose}
                        size={104}
                        still
                      />
                      <figcaption className="text-meta text-muted-foreground">{word}</figcaption>
                    </figure>
                  ))}
                </div>
              </article>
            ))}
          </div>
        </Block>
      </div>
    </main>
  );
}
