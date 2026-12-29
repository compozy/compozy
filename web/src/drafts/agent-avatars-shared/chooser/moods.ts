/** The states that the preview can show. */
import type { HeadMood } from "../contract";
import type { AgentAvatarState } from "@compozy/client-core/identity";
import type { BodyPose } from "../bodies/contract";

interface Mood {
  mood: HeadMood;
  word: string;
  state: AgentAvatarState;
  pose: BodyPose;
  light: "on" | "off";
}

export const MOODS: readonly Mood[] = [
  { mood: "awake", word: "Idle", state: "idle", pose: "wait", light: "on" },
  { mood: "working", word: "Working", state: "working", pose: "work", light: "on" },
  { mood: "asks", word: "Needs you", state: "needs-you", pose: "ask", light: "on" },
  { mood: "problem", word: "Failed", state: "failed", pose: "failed", light: "on" },
  { mood: "asleep", word: "Paused", state: "paused", pose: "sleep", light: "off" },
];
