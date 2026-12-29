/** The head: style, then character, then color. */
import type { AgentAvatarAppearance } from "@compozy/client-core/identity";
import * as m from "@compozy/i18n/messages/agent_looks";
import { useLocale } from "@compozy/i18n/react";
import { Button, localeFormatter } from "@compozy/ui";
import { AgentHead, type CharacterId, type CharacterLook } from "@compozy/ui/agent-looks";
import { Dices } from "@compozy/ui/icons";
import { useState } from "react";

import { isSingular } from "@/lib/plural";
import { profileSpriteUrl } from "@/systems/profiles";

import { agentAvatarColors } from "../../lib/agent-avatar-colors";
import { withAutoAvatarColor } from "../../lib/agent-create-identity";
import {
  BLOB_PAGE,
  STYLES,
  blobOf,
  blobSeeds,
  facesOf,
  familyOf,
  firstOf,
  headKeyOf,
  headOnly,
  styleOf,
  usersOf,
  withCharacter,
  type BlobLook,
  type LookStyle,
  type LooksInUse,
} from "../../lib/agent-look-model";
import { HeadColorStep } from "./color-step";
import { GroupStep } from "./group-step";
import { LookStep } from "./look-step";
import { headName, styleName } from "./look-words";
import { PickGrid } from "./pick-grid";
import { SymbolStep } from "./symbol-step";

const FACE = 54;
const SMALL_FACE = 26;
const COLUMNS = "grid-cols-4 sm:grid-cols-8 sm:gap-y-2";
const AGENTS = localeFormatter(Intl.ListFormat, { type: "conjunction" });
interface HeadStepProps<Look extends AgentAvatarAppearance> {
  look: Look;
  onLook: (next: AgentAvatarAppearance) => void;
}

function CharacterStep({
  look,
  onLook,
  inUse,
}: HeadStepProps<CharacterLook> & { inUse: LooksInUse }) {
  const locale = useLocale();
  const [over, setOver] = useState<string | null>(null);
  const family = familyOf(look);
  const shown = family.find(one => one.id === over)?.id ?? look.character;
  const list = AGENTS(locale);
  const users = usersOf(shown, inUse);
  const usedBy = isSingular(users.length, locale)
    ? m.agent_looks_chooser_used_one
    : m.agent_looks_chooser_used_many;
  const nameOf = (character: CharacterId) => headName({ avatar: "character", character }, locale);
  const title = m.agent_looks_chooser_character({}, { locale });
  return (
    <LookStep
      count={m.agent_looks_chooser_characters_count(
        { count: family.length.toLocaleString(locale) },
        { locale }
      )}
      note={users.length > 0 ? usedBy({ agents: list.format(users) }, { locale }) : null}
      title={title}
      value={nameOf(shown)}
    >
      <PickGrid
        cellClassName="h-19"
        className={COLUMNS}
        label={title}
        onHover={setOver}
        onPick={id => onLook(withCharacter(look, id as CharacterId))}
        picks={family.map(({ id }) => {
          const others = usersOf(id, inUse);
          const name = nameOf(id);
          return {
            id,
            name:
              others.length > 0
                ? m.agent_looks_chooser_pick_used({ name, agents: list.format(others) }, { locale })
                : name,
            picture: <AgentHead look={withCharacter(look, id)} size={FACE} />,
            used: others.length > 0,
          };
        })}
        selected={look.character}
      />
    </LookStep>
  );
}

function BlobStep({
  look,
  onLook,
  name,
  own,
}: HeadStepProps<BlobLook> & {
  /** The seed of new blobs. */
  name: string;
  /** The blob that the agent had when the chooser opened. */
  own: BlobLook | null;
}) {
  const locale = useLocale();
  const [page, setPage] = useState(0);
  const title = m.agent_looks_chooser_blob({}, { locale });
  /** Back on the blob of now, a color that did not change is the one that it had. */
  const wearing = (seed: string): BlobLook =>
    own && seed === own.seed && look.color === own.color ? own : blobOf(seed, look.color);
  return (
    <LookStep
      action={
        <Button onClick={() => setPage(page + 1)} size="xs" type="button" variant="ghost">
          <Dices aria-hidden="true" />
          {m.agent_looks_chooser_blob_more({ count: BLOB_PAGE.toLocaleString(locale) }, { locale })}
        </Button>
      }
      title={title}
      value={
        look.seed === own?.seed
          ? m.agent_looks_chooser_blob_own({}, { locale })
          : m.agent_looks_chooser_blob_new({}, { locale })
      }
    >
      <PickGrid
        cellClassName="h-19"
        className={COLUMNS}
        label={title}
        onPick={seed => onLook(wearing(seed))}
        picks={blobSeeds(name, page, own).map((seed, at) => ({
          id: seed,
          name:
            seed === own?.seed
              ? m.agent_looks_chooser_blob_own_name({}, { locale })
              : m.agent_looks_chooser_blob_number(
                  { number: (page * BLOB_PAGE + at + 1).toLocaleString(locale) },
                  { locale }
                ),
          picture: (
            <AgentHead
              // A new blob saves with a color, so it shows the one that it will have.
              look={
                seed === own?.seed
                  ? wearing(seed)
                  : withAutoAvatarColor(wearing(seed), agentAvatarColors())
              }
              size={FACE}
            />
          ),
        }))}
        selected={look.seed}
      />
    </LookStep>
  );
}

export interface HeadPartProps {
  look: AgentAvatarAppearance;
  onLook: (next: AgentAvatarAppearance) => void;
  /** The seed of new blobs. */
  name: string;
  inUse: LooksInUse;
}

export function HeadPart({ look, onLook, name, inUse }: HeadPartProps) {
  const locale = useLocale();
  const style = styleOf(look);
  /** The last look of each style, so a visit to another style loses nothing. */
  const [last, setLast] = useState<Partial<Record<LookStyle, AgentAvatarAppearance>>>({});
  const [own] = useState(() => {
    const head = headOnly(look);
    return head.avatar === "generated" ? head : null;
  });
  return (
    <>
      <GroupStep
        cellClassName="last:col-span-3 sm:last:col-span-2"
        className="grid-cols-3 sm:grid-cols-4"
        groups={STYLES.map(id => ({
          id,
          name: styleName(id, locale),
          pictures: facesOf(id).map(face => (
            <AgentHead
              key={headKeyOf(face)}
              look={face}
              size={SMALL_FACE}
              spriteUrl={profileSpriteUrl}
            />
          )),
        }))}
        onPick={next => {
          if (next === style) return;
          setLast({ ...last, [style]: look });
          const kept = last[next] ?? (next === "blobs" ? own : null);
          onLook(kept ?? firstOf(next, look, name));
        }}
        title={m.agent_looks_chooser_style({}, { locale })}
        value={style}
      />
      {look.avatar === "character" ? (
        <CharacterStep inUse={inUse} key={style} look={look} onLook={onLook} />
      ) : null}
      {look.avatar === "generated" ? (
        <BlobStep look={look} name={name} onLook={onLook} own={own} />
      ) : null}
      {look.avatar === "icon" || look.avatar === "emoji" ? (
        <LookStep title={styleName("symbol", locale)} value={headName(look, locale)}>
          <SymbolStep look={look} onLook={onLook} />
        </LookStep>
      ) : (
        <HeadColorStep look={look} onLook={onLook} />
      )}
    </>
  );
}
