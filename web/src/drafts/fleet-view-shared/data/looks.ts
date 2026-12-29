/**
 * The avatar of each always-on agent, by its name. The same agent has the same look in every
 * state of the map, as in the lists, the tabs and the panel.
 */
import { bodyForName } from "../../agent-avatars-shared/bodies/library";
import type { BodyId, BodyLook } from "../../agent-avatars-shared/bodies/contract";
import type { AgentLook, CharacterId } from "../../agent-avatars-shared/contract";

/** The face that the app makes from a name. */
const blob = (seed: string): AgentLook => ({ avatar: "generated", seed });

/** A character of the library in its own color. */
const drawn = (character: CharacterId): AgentLook => ({ avatar: "character", character });

const LOOKS: Readonly<Record<string, AgentLook>> = {
  // `day` and `always-on`: every kind of look.
  Maestro: drawn("robots/visor"),
  "Merge gate": drawn("monsters/fuzz"),
  // The blue face that this agent has in the app now.
  "Release watch": blob("Release watch"),
  "Issue triage": drawn("people/headphones"),
  "Docs keeper": { avatar: "emoji", emoji: "🦉" },
  Cleaner: drawn("animals/octopus"),
  "Package watch": { avatar: "icon", icon: "package", color: "#2aa8a8" },
  "Test doctor": drawn("people/silver-curls"),
  "Cost watch": drawn("animals/penguin"),
  // The rest of the crowd in `always-on-many`.
  "Backup watch": blob("Backup watch"),
  "Inbox helper": drawn("animals/parrot"),
  "Meeting notes": { avatar: "emoji", emoji: "📝" },
  "Review helper": drawn("gadgets/lens"),
  "Design check": { avatar: "emoji", emoji: "🎨" },
  Changelog: blob("Changelog"),
  Translator: { avatar: "icon", icon: "languages", color: "#5e8bff" },
  "Link check": drawn("monsters/trio"),
  "Demo keeper": drawn("people/beret"),
  "Price watch": drawn("people/flat-cap"),
  "Search watch": drawn("monsters/snoop"),
  "Log reader": drawn("gadgets/tape"),
  "Speed watch": { avatar: "icon", icon: "gauge", color: "#e0a030" },
  "Uptime watch": blob("Uptime watch"),
  "Certificate watch": drawn("gadgets/floppy"),
};

/** The look of an always-on agent. A name without a look is a mistake in the data. */
export function lookOf(name: string): AgentLook {
  const look = LOOKS[name];
  if (!look) throw new Error(`No look for the agent ${name}`);
  return look;
}

/** The bodies of the agents that a reviewer sees first. The others get one from their name. */
const BODIES_BY_NAME: Readonly<Record<string, BodyId>> = {
  Maestro: "outfits/hero",
  "Merge gate": "rides/walker",
  "Release watch": "rides/saucer",
  "Issue triage": "outfits/overalls",
  "Docs keeper": "outfits/wizard",
  Cleaner: "odd/spring",
  "Package watch": "odd/box",
  "Test doctor": "odd/ghost",
  "Cost watch": "rides/duck",
  "Backup watch": "outfits/astronaut",
};

export function bodyLookOf(name: string): BodyLook {
  return { body: BODIES_BY_NAME[name] ?? bodyForName(name).id };
}
