/** The six agents of the prototype, each with one head and one body, and the sessions beside them. */
import type { AgentAvatarState } from "@compozy/client-core/identity";

import { bodyForName } from "../agent-avatars-shared/bodies/library";
import type { BodyId, BodyLook } from "../agent-avatars-shared/bodies/contract";
import type { AgentLook, AvatarFamily, CharacterLook } from "../agent-avatars-shared/contract";
import { CHARACTERS } from "../agent-avatars-shared/library/characters";
import type { ListedAgent } from "../always-on-agents-shared/agents-page";
import type { AgentAppearance } from "../always-on-agents-shared/agent-state";
import { LISTED_ALWAYS_ON, LISTED_ON_DEMAND } from "../always-on-agents-shared/agents-fixtures";

export interface CastAgent {
  name: string;
  label: string;
  look: AgentLook;
  /** Only the map shows it. */
  body: BodyLook;
  provider: "claude" | "codex" | "gemini";
  model: string;
  state: AgentAvatarState;
  /** What it does now, or its question. */
  now: string;
  scope: string;
}

/** A character by its name. A family without it gives its first one. */
function character(family: AvatarFamily, name: string): CharacterLook {
  const drawn = CHARACTERS[family];
  const found =
    drawn.find(one => one.id === `${family}/${name}`) ?? drawn[0] ?? CHARACTERS.robots[0]!;
  return { avatar: "character", character: found.id };
}

/** General never chose a body, so its name gives one. */
const BY_GENERAL = bodyForName("general").id;
/** Six agents, six bodies: another agent gives way to the body of General. */
const chosen = (body: BodyId): BodyLook => ({
  body: body === BY_GENERAL ? "outfits/knight" : body,
});

export const CAST: readonly CastAgent[] = [
  {
    name: "orchestrator",
    label: "Orchestrator",
    look: character("robots", "bolt"),
    body: chosen("outfits/hero"),
    provider: "claude",
    model: "claude-opus-5-5",
    state: "working",
    now: "Handing out the next 3 tasks",
    scope: "compozy",
  },
  {
    name: "triage",
    label: "Triage Lead",
    look: character("monsters", "jack"),
    body: chosen("outfits/overalls"),
    provider: "claude",
    model: "claude-opus-5-5",
    state: "needs-you",
    now: "Close 3 duplicate issues?",
    scope: "compozy",
  },
  {
    name: "reviewer",
    label: "Reviewer",
    look: character("people", "top-bun"),
    body: chosen("outfits/wizard"),
    provider: "codex",
    model: "gpt-6-astra",
    state: "failed",
    now: "The last check failed",
    scope: "reloaddev",
  },
  {
    name: "general",
    label: "General",
    look: { avatar: "generated", seed: "general" },
    body: { body: BY_GENERAL },
    provider: "claude",
    model: "claude-opus-5-5",
    state: "working",
    now: "Reading the new pull requests",
    scope: "advos",
  },
  {
    name: "release-captain",
    label: "Release Captain",
    look: { avatar: "icon", icon: "compass", color: "#2aa8a8" },
    body: chosen("rides/saucer"),
    provider: "codex",
    model: "gpt-6-astra",
    state: "paused",
    now: "Paused by you",
    scope: "@user",
  },
  {
    name: "scout",
    label: "Scout",
    look: { avatar: "emoji", emoji: "🔭", color: "#e8b04a" },
    body: chosen("odd/spring"),
    provider: "gemini",
    model: "gemini-3-pro",
    state: "idle",
    now: "Next check in 26 min",
    scope: "compozy",
  },
];

const BY_NAME = new Map(CAST.map(agent => [agent.name, agent]));

/** The appearance for a component of now. A character passes through `AvatarBridge`. */
export function appearanceOf({ look, name }: Pick<CastAgent, "look" | "name">): AgentAppearance {
  return look.avatar === "character" ? { avatar: "generated", seed: name } : look;
}

export type LooksByLabel = Readonly<Record<string, AgentLook>>;

/** Each look, by the name that people read. */
export const CAST_LOOKS: LooksByLabel = Object.fromEntries(
  CAST.map(({ label, look }) => [label, look])
);

export const CAST_IN_USE = CAST.map(({ label, look }) => ({ label, look }));

function withCastLook(agent: ListedAgent): ListedAgent {
  const cast = BY_NAME.get(agent.name);
  return cast ? { ...agent, appearance: appearanceOf(cast) } : agent;
}

/** The agents page of the drafts, with the looks of the cast. */
export const LISTED = {
  alwaysOn: LISTED_ALWAYS_ON.map(withCastLook),
  onDemand: LISTED_ON_DEMAND.map(withCastLook),
};

/** All six as always-on agents, for the places that show only those. */
export const CAST_LISTED: readonly ListedAgent[] = CAST.map(agent => ({
  name: agent.name,
  label: agent.label,
  description: agent.now,
  kind: "always_on",
  provider: agent.provider,
  model: agent.model,
  appearance: appearanceOf(agent),
  scopes: [agent.scope],
  active: agent.state === "working" ? 1 : 0,
  places: [{ scope: agent.scope, state: agent.state, now: agent.now }],
}));
