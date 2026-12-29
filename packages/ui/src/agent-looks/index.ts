/**
 * Agent heads: the contract, the library and the drawings. The app shell can use only the entries
 * and the names from here. It draws a head through `AgentAvatar`, which loads the drawings later.
 */
export type * from "./contract";
export type { CharacterEntry } from "./catalog";
export { MOOD_OF_STATE } from "./contract";
export { CHARACTER_ENTRIES, characterEntryOf } from "./entries";
export { AgentHead, type AgentHeadProps } from "./library/agent-head";
export { LookAvatar, type LookAvatarProps } from "./library/avatar";
export { CHARACTERS, characterOf } from "./library/characters";
export { darkPageInk, tonesOf } from "./library/tones";
export { characterName, familyName } from "./names";
