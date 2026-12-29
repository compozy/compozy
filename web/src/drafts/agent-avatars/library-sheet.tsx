/** All characters by family, each with its five moods and its colors. */
import { useState } from "react";

import { PillGroup, cn } from "@compozy/ui";

import { MOODS } from "../agent-avatars-shared/chooser/moods";
import { SWATCHES, avoids, FAMILIES, STYLE_NAME } from "../agent-avatars-shared/chooser/model";
import type { AvatarFamily, CharacterDefinition } from "../agent-avatars-shared/contract";
import { AgentHead } from "../agent-avatars-shared/library/agent-head";
import { CHARACTERS } from "../agent-avatars-shared/library/characters";

type Shown = AvatarFamily | "all";

const ITEMS = [
  { value: "all" as const, label: "All" },
  ...FAMILIES.map(family => ({ value: family, label: STYLE_NAME[family] })),
];
const MOOD_FACE = 52;
const COLOR_FACE = 26;

const COLORS = [{ label: "Its own color", value: undefined }, ...SWATCHES];

function CharacterCard({ character }: { character: CharacterDefinition }) {
  const [color, setColor] = useState<string | undefined>(undefined);
  const look = { avatar: "character", character: character.id } as const;

  return (
    <article className="flex min-w-0 flex-col gap-3 rounded-lg border border-line bg-card p-4">
      <h3 className="text-small-body font-medium text-fg-strong">{character.name}</h3>
      <div className="flex items-center justify-between">
        {MOODS.map(({ mood, word }) => (
          <span aria-label={word} key={mood} role="img" title={word}>
            <AgentHead look={{ ...look, color }} mood={mood} size={MOOD_FACE} />
          </span>
        ))}
      </div>
      <div aria-label="Color" className="-mx-1 flex items-center justify-between" role="group">
        {COLORS.map(one => {
          const unclear = one.value !== undefined && avoids(character, one.value);
          return (
            <button
              aria-label={one.label}
              aria-pressed={one.value === color}
              className={cn(
                "grid size-8 cursor-pointer place-items-center rounded-md outline-none hover:bg-hover focus-visible:shadow-focus-ring disabled:cursor-default disabled:opacity-30 disabled:hover:bg-transparent",
                one.value === color && "bg-selected"
              )}
              disabled={unclear}
              key={one.label}
              onClick={() => setColor(one.value)}
              type="button"
            >
              <AgentHead look={{ ...look, color: one.value }} size={COLOR_FACE} />
            </button>
          );
        })}
      </div>
    </article>
  );
}

export function LibrarySheet() {
  const [shown, setShown] = useState<Shown>("all");
  const families = FAMILIES.filter(family => shown === "all" || shown === family);
  return (
    <main className="relative h-dvh overflow-y-auto bg-canvas text-fg">
      <h1 className="sr-only">All characters</h1>
      <div className="sticky top-0 z-10 flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line bg-canvas px-6 py-3 max-[760px]:px-4">
        <PillGroup
          aria-label="Family"
          className="max-[760px]:gap-0"
          items={ITEMS}
          onChange={setShown}
          size="md"
          value={shown}
        />
        <p className="text-meta text-muted-foreground min-[761px]:ml-auto">
          {MOODS.map(({ word }) => word).join(" · ")}
        </p>
      </div>
      <div className="flex flex-col gap-8 px-6 py-6 max-[760px]:px-4">
        {families.map(family => (
          <section aria-label={STYLE_NAME[family]} className="flex flex-col gap-3" key={family}>
            <h2 className="flex items-baseline gap-2 text-heading font-medium text-fg-strong">
              {STYLE_NAME[family]}
              <span className="text-meta font-normal text-subtle">{CHARACTERS[family].length}</span>
            </h2>
            <div className="grid grid-cols-[repeat(auto-fill,minmax(20rem,1fr))] gap-3">
              {CHARACTERS[family].map(character => (
                <CharacterCard character={character} key={character.id} />
              ))}
            </div>
          </section>
        ))}
      </div>
    </main>
  );
}
