/**
 * The contract between the fleet view's data, its stage and its three place styles. The layout
 * places sessions on a grid; a style projects the grid to pixels and draws the place around it.
 */
import type { ComponentType } from "react";

import type { BodyLook } from "@compozy/ui/agent-bodies";
import type { AgentLook } from "@compozy/ui/agent-looks";

import type { ComputerIconKind, ComputerPlatform } from "@/systems/computers/types";

export type PlaceStyleId = "offices" | "city" | "islands";

/** The drawn character. It stands for the provider, so the owner reads who does what from afar. */
export type Species = "robot" | "monster" | "worker" | "visitor";

export type FleetSessionState =
  | "working"
  | "needs_you"
  /** Waits for another session, not for the owner. */
  | "waiting"
  | "done"
  | "failed"
  | "idle"
  /** Last known state of a session on a computer that does not answer. */
  | "asleep";

export type FleetComputerLink =
  | "online"
  | "connecting"
  | "reconnecting"
  | "offline"
  | "failed"
  | "incompatible"
  | "needs_pro"
  /** The owner turned it off in Settings. */
  | "disabled";

/** The machine itself. Its icon shows on every place that names the computer. */
export type ComputerDevice =
  | "macbook"
  | "mac-studio"
  | "mac-mini"
  | "imac"
  | "pc-laptop"
  | "pc-tower"
  | "server"
  | "cloud";

/** What an always-on agent adds to its session. Work and questions stay in `FleetSession.state`. */
export interface AlwaysOn {
  /** Its heartbeat runs now. */
  checking?: boolean;
  /** Clock time of the next heartbeat, for example "15:00". Absent when it is paused. */
  nextCheck?: string;
  /** Set when it is paused: the reason as one full text, such as "Paused by you." */
  pausedReason?: string;
  /** The agent on its computer. Its home keeps the seat when the agent gets another session. */
  agentId?: string;
}

export interface FleetChoice {
  id: string;
  label: string;
}

/** What the owner can answer on the map. */
export interface FleetInteraction {
  /** The key of the pending approval or question on its computer. */
  id: string;
  kind: "approval" | "question";
  /** Up to three short choices. Absent: the card opens the session. */
  choices?: readonly FleetChoice[];
  /** The full action that an approval allows. */
  action?: string;
  /** The card cannot show the full action, so it opens the session and its choices only reject. */
  incomplete?: { readonly hiddenFields: readonly string[] };
  /** ISO time of the question. The longest wait comes first. */
  waitingSince?: string;
}

export interface FleetSession {
  id: string;
  title: string;
  computerId: string;
  /** The session that started it. It can live on another computer or be absent from the snapshot. */
  parentId: string | null;
  /** Its leader exists but the viewer cannot see it, or it is not in the picture. */
  parentHidden?: boolean;
  project: string;
  /** The agent that runs it, by its label when this computer knows one. */
  agentName?: string;
  provider: string;
  species: Species;
  state: FleetSessionState;
  /** One short line: what it does now. */
  activity: string;
  /** What it asks the owner, when `state` is `needs_you`. */
  question?: string;
  /** The pending approval or question behind `question`. Absent: only the session can answer. */
  interaction?: FleetInteraction;
  /** Set for the main session of an always-on agent. It lives in the place and never leaves. */
  alwaysOn?: AlwaysOn;
  /** The avatar of the agent. Each always-on session has one, and every place shows the same. */
  look?: AgentLook;
  /** The body of an always-on agent on the map. */
  body?: BodyLook;
  startedAt: string;
  /**
   * Its work keeps its own place, although its state says rest. It started or finished a moment
   * ago, or it had work when its computer went away.
   */
  recent?: boolean;
}

export interface FleetComputer {
  id: string;
  name: string;
  /** Absent when an older computer does not report its machine. */
  device?: ComputerDevice;
  /** What gives the icon of a computer without `device`. */
  platform?: ComputerPlatform;
  iconKind?: ComputerIconKind;
  /** The machine in the words of its owner, for example "Mac Studio". Empty when unknown. */
  model: string;
  link: FleetComputerLink;
  /** Set when the link is not `online`, for example "2 hours ago". */
  lastSeen?: string;
  /** The catalog of this computer failed. Only this place shows the error and Retry. */
  catalogFailed?: boolean;
  /** Finished sessions that the map did not load. The sessions of a snapshot do not have them. */
  moreFinished?: number;
  /** This is the computer that runs the app. */
  local?: boolean;
}

/** What became of an answer. A failure gives its reason in the words of the owner. */
export type FleetAnswerResult =
  | { outcome: "answered" }
  | { outcome: "answered_elsewhere" }
  | { outcome: "failed"; message: string };

/** The answer always goes to the computer of the session. */
export type OnAnswer = (session: FleetSession, choiceId: string) => Promise<FleetAnswerResult>;

export type OnRetryComputer = (computerId: string) => void;

export interface FleetMessage {
  id: string;
  from: string;
  to: string;
  kind: "started" | "message" | "file" | "answer";
  /** Newer messages draw stronger. Seconds before now. */
  ageSeconds: number;
}

export interface FleetSnapshot {
  computers: readonly FleetComputer[];
  sessions: readonly FleetSession[];
  messages: readonly FleetMessage[];
  status: "loading" | "ready" | "failed";
}

/** How much a zoom level shows. `far`: places and counts. `mid`: names. `near`: names and activity. */
export type Detail = "far" | "mid" | "near";

/** A point on a place's grid. `level` is the height step: leaders stand above their children. */
export interface GridPoint {
  u: number;
  v: number;
  level: number;
}

export interface Seat {
  id: string;
  /** `group` stands for sessions that fold together, such as finished or overflow children. */
  kind: "leader" | "child" | "group";
  at: GridPoint;
  /** One id for a leader or child, all folded ids for a group. */
  sessionIds: readonly string[];
  parentSeatId: string | null;
  familyId: string;
  /** The home of an always-on agent. It has this seat with or without work. */
  home?: boolean;
  /** This leader stands for its whole team, so its name has the counts of the team. */
  team?: boolean;
}

export interface FamilyPlan {
  id: string;
  leaderSeatId: string | null;
  seatIds: readonly string[];
  /** Grid rectangle that holds the family, margins included. */
  area: { u: number; v: number; width: number; depth: number };
}

export interface PlacePlan {
  computerId: string;
  /** Grid size of the place. */
  width: number;
  depth: number;
  families: readonly FamilyPlan[];
  seats: readonly Seat[];
  /** World pixels of the grid origin, set by the world layout. */
  origin: { x: number; y: number };
  /** World pixels of everything the place draws, set by the world layout. */
  bounds: { x: number; y: number; width: number; height: number };
}

export interface WorldPlan {
  width: number;
  height: number;
  places: readonly PlacePlan[];
}

/** What a style tells the layout. The layout knows no style by name. */
export interface PlaceMetrics {
  /** Grid cells between two seats, so names never touch. */
  seatPitch: { u: number; v: number };
  familyGap: number;
  /** Grid cells around the families. */
  margin: number;
  minPlace: { width: number; depth: number };
  /** Height step of an always-on home, from 0 to 1. Absent: 1, like a leader. */
  homeLevel?: number;
  /** What has a seat: each team, everyone in one room, or each root of a list. Absent: the teams. */
  show?: "teams" | "room" | "list";
  /** World pixels between two places. */
  placeGap: number;
  /** Grid to place-local pixels, at zoom 1. */
  project: (point: GridPoint) => { x: number; y: number };
  /** Extra pixels the drawing needs around the projected grid. */
  overflow: { top: number; right: number; bottom: number; left: number };
}

export interface GroundProps {
  plan: PlacePlan;
  computer: FleetComputer;
  detail: Detail;
}

export interface SeatArtProps {
  /** The place of the seat, for art that stands in front of its home. */
  plan: PlacePlan;
  seat: Seat;
  /** The leader, the child, or the first session of a group. */
  session: FleetSession;
  detail: Detail;
}

/** One place style. The stage draws characters, names, links and controls the same way on all. */
export interface PlaceStyle {
  id: PlaceStyleId;
  metrics: PlaceMetrics;
  /** Everything behind the characters: floor, walls, land, streets. The stage draws the name. */
  Ground: ComponentType<GroundProps>;
  /** What stands behind a character, such as a chair or a roof. */
  SeatBack: ComponentType<SeatArtProps>;
  /** What stands in front of a character, such as a desk. */
  SeatFront: ComponentType<SeatArtProps>;
  /** The calm plane between the places. */
  Backdrop: ComponentType;
  /** Static preview for the style picker. */
  Thumbnail: ComponentType;
}
