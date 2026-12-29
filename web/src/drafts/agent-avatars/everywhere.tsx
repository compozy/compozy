/** The same six agents in each place of the app. A column is one agent, so its face never changes. */
import { useState } from "react";

import { cn } from "@compozy/ui";

import { AgentIdentityCatalogContext } from "@/systems/agent/lib/agent-identity-context";

import { TeamSection } from "../always-on-agents-list/team-section";
import { AgentHead } from "../agent-avatars-shared/library/agent-head";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { AvatarBridge } from "./avatar-bridge";
import { CAST, CAST_LISTED, CAST_LOOKS, type CastAgent } from "./cast";
import { NormalSessions } from "./normal-sessions";
import { PLACES } from "./places-list";
import { useCatalog } from "./hooks/use-catalog";

const NARROW = "(max-width: 1100px)";
const GRID = "grid grid-cols-[6.5rem_repeat(6,minmax(0,1fr))] gap-x-3";

const KIND: Readonly<Record<CastAgent["look"]["avatar"], string>> = {
  character: "Character",
  generated: "Blob",
  icon: "Icon",
  emoji: "Emoji",
};

function Face({ agent, size }: { agent: CastAgent; size: number }) {
  return (
    <>
      <AgentHead look={agent.look} size={size} />
      <span className="max-w-full truncate text-small-body font-medium text-fg-strong">
        {agent.label}
      </span>
    </>
  );
}

function Columns() {
  return (
    <>
      <div className={cn(GRID, "sticky top-0 z-20 border-b border-line bg-canvas py-3")}>
        <span />
        {CAST.map(agent => (
          <div className="flex min-w-0 flex-col items-center gap-1" key={agent.name}>
            <Face agent={agent} size={52} />
            <span className="text-meta text-subtle">{KIND[agent.look.avatar]}</span>
          </div>
        ))}
      </div>
      <div className="flex flex-col gap-4 py-4">
        {PLACES.map(place => (
          <section aria-label={place.name} className={cn(GRID, "items-start")} key={place.id}>
            <div>
              <h2 className="text-small-body font-medium text-fg">{place.name}</h2>
              <p className="text-meta text-subtle">{place.size}</p>
            </div>
            {CAST.map(agent => (
              <div className="min-w-0" key={agent.name}>
                <place.Seat agent={agent} />
              </div>
            ))}
          </section>
        ))}
      </div>
    </>
  );
}

/** Less room: one agent at a time, in all places. */
function OneAgent() {
  const [name, setName] = useState(CAST[0]!.name);
  const agent = CAST.find(one => one.name === name) ?? CAST[0]!;
  return (
    <>
      <div
        aria-label="Agent"
        className="sticky top-0 z-20 grid grid-cols-6 gap-1 border-b border-line bg-canvas py-2"
        role="group"
      >
        {CAST.map(one => (
          <button
            aria-label={one.label}
            aria-pressed={one.name === name}
            className={cn(
              "grid h-13 cursor-pointer place-items-center rounded-md outline-none hover:bg-hover focus-visible:shadow-focus-ring",
              one.name === name && "bg-selected ring-2 ring-fg-strong ring-inset"
            )}
            key={one.name}
            onClick={() => setName(one.name)}
            type="button"
          >
            <AgentHead look={one.look} size={38} />
          </button>
        ))}
      </div>
      <div className="mx-auto flex max-w-sm flex-col gap-4 py-4">
        {PLACES.map(place => (
          <section aria-label={place.name} className="flex min-w-0 flex-col gap-1.5" key={place.id}>
            <h2 className="flex items-baseline gap-2 text-small-body font-medium text-fg">
              {place.name}
              <span className="text-meta font-normal text-subtle">{place.size}</span>
            </h2>
            <place.Seat agent={agent} />
          </section>
        ))}
      </div>
    </>
  );
}

export function EverywhereSheet() {
  const narrow = useMediaQuery(NARROW);
  return (
    <AgentIdentityCatalogContext value={useCatalog}>
      <AvatarBridge looks={CAST_LOOKS}>
        <main className="relative h-dvh overflow-y-auto bg-canvas px-6 text-fg max-[760px]:px-4">
          <h1 className="sr-only">One face in all places</h1>
          {narrow ? <OneAgent /> : <Columns />}
          <div className="border-t border-line py-5">
            <TeamSection agents={CAST_LISTED} label="Always-on" view="cards" />
          </div>
          <NormalSessions />
        </main>
      </AvatarBridge>
    </AgentIdentityCatalogContext>
  );
}
