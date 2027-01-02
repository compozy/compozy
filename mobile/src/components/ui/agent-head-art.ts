import {
  formatHexColor,
  parseHexColor,
  type AgentAvatarAppearance,
  type AgentAvatarState,
  type AgentCharacterId,
  type IdentityTheme,
} from "@compozy/client-core/identity";
import { parse, type JsxAST } from "react-native-svg";

// The heads have one source. These two files hold only types and color rules, and no web code.
import { MOOD_OF_STATE, type HeadMood } from "../../../../packages/ui/src/agent-looks/contract";
import { darkPageInk, tonesOf } from "../../../../packages/ui/src/agent-looks/library/tones";
import { headMarkup, type HeadArt } from "./agent-head-format";
import { mixOklab } from "./mix-oklab";

export type CharacterAppearance = Extract<AgentAvatarAppearance, { avatar: "character" }>;

/** Below this size a head uses its drawing with fewer parts, as in the web app. */
const SMALL_BELOW = 24;

/** The art loads with the first head, so a phone without one never reads it. */
const art = () => require("./agent-heads.generated.json") as HeadArt;

/** The color that a character wears without a color of its agent. */
export const characterColor = (character: AgentCharacterId): string =>
  art().heads[character]!.color;

function headXml(
  character: AgentCharacterId,
  mood: HeadMood,
  small: boolean,
  color: string,
  dark: boolean
) {
  const { mix, heads, ...pools } = art();
  const head = heads[character]!;
  const tones = tonesOf(color);
  // On a dark page the outline is lighter, so the head does not look smaller.
  const ink = dark ? darkPageInk(color) : tones.ink;
  const skinInk = mixOklab(parseHexColor(mix.with)!, parseHexColor(ink)!, mix.share);
  const colors: Record<string, string> = {
    $b: tones.base,
    $l: tones.light,
    $d: tones.dark,
    $i: ink,
    $p: formatHexColor(skinInk),
  };
  const markup = headMarkup(pools, small ? head.small : head.normal, mood);
  return `<svg viewBox='0 0 120 120'><g stroke-linejoin='round' stroke-linecap='round'>${markup.replace(/\$[bldip]/g, name => colors[name]!)}</g></svg>`;
}

const CACHE_LIMIT = 256;
const cache = new Map<string, JsxAST | null>();

/**
 * One head, ready to draw. The same agent shows in many rows, so a head that was read once comes
 * from memory while a list scrolls.
 */
export function agentHead(
  look: CharacterAppearance,
  state: AgentAvatarState,
  size: number,
  theme: IdentityTheme
): JsxAST | null {
  const { character, color = characterColor(character) } = look;
  const mood = MOOD_OF_STATE[state];
  const small = size < SMALL_BELOW;
  const key = [character, color, mood, small, theme].join("\0");
  const known = cache.get(key);
  if (known) return known;
  const head = parse(headXml(character, mood, small, color, theme === "dark"));
  if (cache.size >= CACHE_LIMIT) {
    const oldest = cache.keys().next().value;
    if (oldest !== undefined) cache.delete(oldest);
  }
  cache.set(key, head);
  return head;
}
