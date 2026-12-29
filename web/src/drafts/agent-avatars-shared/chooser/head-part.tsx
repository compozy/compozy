/** The head: style, then character, then color. */
import { Dices } from "@compozy/ui/icons";
import { useState } from "react";

import { Button } from "@compozy/ui";

import type { AgentLook, CharacterLook } from "../contract";
import { AgentHead } from "../library/agent-head";
import { CHARACTERS } from "../library/characters";
import { HeadColorStep } from "./color-step";
import { GroupStep } from "./group-step";
import {
  BLOB_PAGE,
  STYLES,
  STYLE_NAME,
  blobsOf,
  facesOf,
  firstOf,
  lookOf,
  nameOf,
  styleOf,
  usersOf,
  withCharacter,
  type BlobLook,
  type LookStyle,
  type LooksInUse,
} from "./model";
import { PickGrid } from "./pick-grid";
import { Step } from "./step";
import { SymbolStep } from "./symbol-step";

const FACE = 54;
const SMALL_FACE = 26;
const COLUMNS = "grid-cols-4 sm:grid-cols-8 sm:gap-y-2";

const STYLE_GROUPS = STYLES.map(style => ({
  id: style,
  name: STYLE_NAME[style],
  pictures: facesOf(style).map((look, at) => (
    // The faces of a cell never move.
    // oxlint-disable-next-line react/no-array-index-key
    <AgentHead key={at} look={look} size={SMALL_FACE} />
  )),
}));

interface StepProps<Look extends AgentLook> {
  look: Look;
  onLook: (next: AgentLook) => void;
}

function CharacterStep({ look, onLook, inUse }: StepProps<CharacterLook> & { inUse: LooksInUse }) {
  const [over, setOver] = useState<string | null>(null);
  const family = CHARACTERS[styleOf(look) as keyof typeof CHARACTERS];
  const shown =
    family.find(one => one.id === over) ?? family.find(one => one.id === look.character);
  const users = shown ? usersOf(shown.id, inUse) : [];
  const color = look.color;
  return (
    <Step
      count={`${family.length} characters`}
      note={users.length > 0 ? `${users.join(" and ")} has it too` : null}
      title="Character"
      value={shown?.name ?? nameOf(look)}
    >
      <PickGrid
        cellClassName="h-19"
        className={COLUMNS}
        label="Character"
        onHover={setOver}
        onPick={id => onLook(withCharacter(look, id as CharacterLook["character"]))}
        picks={family.map(one => ({
          id: one.id,
          name: one.name,
          picture: (
            <AgentHead
              look={color ? withCharacter({ ...look, color }, one.id) : lookOf(one)}
              size={FACE}
            />
          ),
        }))}
        selected={look.character}
      />
    </Step>
  );
}

function BlobStep({
  look,
  onLook,
  name,
  own,
}: StepProps<BlobLook> & { name: string; own: BlobLook | null }) {
  const [page, setPage] = useState(0);
  const seeds = blobsOf(name, page, own);
  return (
    <Step
      action={
        <Button onClick={() => setPage(page + 1)} size="xs" type="button" variant="ghost">
          <Dices aria-hidden="true" />
          {`${BLOB_PAGE} more`}
        </Button>
      }
      title="Blob"
      value={look.seed === own?.seed ? "The one it has" : "New"}
    >
      <PickGrid
        cellClassName="h-19"
        className={COLUMNS}
        label="Blob"
        onPick={seed => onLook({ avatar: "generated", seed, color: look.color })}
        picks={seeds.map((seed, at) => ({
          id: seed,
          name: seed === own?.seed ? "The blob it has" : `Blob ${at + 1}`,
          picture: (
            <AgentHead look={{ avatar: "generated", seed, color: look.color }} size={FACE} />
          ),
        }))}
        selected={look.seed}
      />
    </Step>
  );
}

export interface HeadPartProps {
  look: AgentLook;
  onLook: (next: AgentLook) => void;
  /** The seed of new blobs. */
  name: string;
  inUse: LooksInUse;
}

export function HeadPart({ look, onLook, name, inUse }: HeadPartProps) {
  const style = styleOf(look);
  /** The last look of each style, so a visit to another style loses nothing. */
  const [last, setLast] = useState<Partial<Record<LookStyle, AgentLook>>>({});
  const [own] = useState(() => (look.avatar === "generated" ? look : null));
  return (
    <>
      <GroupStep
        cellClassName="last:col-span-3 sm:last:col-span-2"
        className="grid-cols-3 sm:grid-cols-4"
        groups={STYLE_GROUPS}
        onPick={next => {
          if (next === style) return;
          setLast({ ...last, [style]: look });
          const kept = last[next] ?? (next === "blobs" ? own : null);
          onLook(kept ?? firstOf(next, look, name));
        }}
        title="Style"
        value={style}
      />
      {look.avatar === "character" ? (
        <CharacterStep inUse={inUse} key={style} look={look} onLook={onLook} />
      ) : null}
      {look.avatar === "generated" ? (
        <BlobStep look={look} name={name} onLook={onLook} own={own} />
      ) : null}
      {look.avatar === "icon" || look.avatar === "emoji" ? (
        <Step title={STYLE_NAME.symbol} value={nameOf(look)}>
          <SymbolStep look={look} onLook={onLook} />
        </Step>
      ) : (
        <HeadColorStep look={look} onLook={onLook} />
      )}
    </>
  );
}
