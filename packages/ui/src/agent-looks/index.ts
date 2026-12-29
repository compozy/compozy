/** Agent heads: the contract, the library and the drawings. Loads with the app. */
export type * from "./contract";
export { MOOD_OF_STATE } from "./contract";
export { AgentHead, type AgentHeadProps } from "./library/agent-head";
export { LookAvatar, type LookAvatarProps } from "./library/avatar";
export { CHARACTERS, characterOf } from "./library/characters";
export { darkPageInk, tonesOf } from "./library/tones";
export { characterName, familyName } from "./names";
