import type { ReactNode } from "react";

/** What a message is for. It selects the icon and the color of the icon. */
export type TalkKind = "question" | "decision" | "handoff" | "problem" | "result" | "note";

export interface TalkParticipant {
  id: string;
  name: string;
  /** CSS color of the participant in every chart. */
  color: string;
  /** The person who reads the chart. Messages from and to them have the needs-you color. */
  self?: boolean;
}

/** Draws the face of a participant at the given size in px. */
export type RenderTalkMark = (id: string, size: number) => ReactNode;

export interface TalkMessage {
  /** Number of the message. It decides the order for equal times. */
  seq: number;
  /** Epoch milliseconds. */
  at: number;
  from: string;
  to: readonly string[];
  kind: TalkKind;
  headline: string;
}

/** Messages between two participants. `a` sorts before `b`. */
export interface TalkPair {
  a: string;
  b: string;
  /** Messages from `a` to `b`. */
  ab: number;
  /** Messages from `b` to `a`. */
  ba: number;
}

export type TalkNodeState = "working" | "attention" | "waiting" | "idle" | "failed" | "done";

export interface TalkNode extends TalkParticipant {
  state: TalkNodeState;
  /** The state in words, for example "Waits for lead". */
  stateText: string;
  detail?: string;
  /** What it does now. */
  doing?: string;
  /** Stands in the middle of the map. The first node takes the place when no node has it. */
  center?: boolean;
}

/** One direction of a pair. */
export interface TalkDirection {
  from: string;
  to: string;
}
