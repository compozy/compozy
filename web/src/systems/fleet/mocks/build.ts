/** Small builders for snapshots. The clock is fixed, so every load of a state is identical. */
import {
  COMPUTERS_PRO,
  LOCAL_COMPUTER,
  type ComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import type {
  AlwaysOn,
  FleetComputer,
  FleetComputerLink,
  FleetInteraction,
  FleetMessage,
  FleetSession,
  FleetSessionState,
  FleetSnapshot,
} from "../contract";
import { speciesOf } from "../lib/species";
import { machineOf } from "./devices";
import { bodyLookOf, lookOf } from "./looks";

const NOW_MS = Date.parse("2026-12-28T17:00:00Z");
const MINUTE_MS = 60_000;

export function minutesAgo(minutes: number): string {
  return new Date(NOW_MS - minutes * MINUTE_MS).toISOString();
}

export interface SessionSeed {
  id: string;
  on: FleetComputer;
  title: string;
  activity: string;
  parent?: string;
  project?: string;
  provider?: string;
  state?: FleetSessionState;
  question?: string;
  /** For a question that "Allow" and "Not now" do not answer. */
  choices?: readonly string[];
  alwaysOn?: AlwaysOn;
  /** Minutes since the start. */
  age: number;
}

/** What the card of a question offers. The session worked for half of its life before it asked. */
export function interactionOf(
  { id, startedAt }: Pick<FleetSession, "id" | "startedAt">,
  choices?: readonly string[]
): FleetInteraction {
  const ask = {
    id: `${id}-ask`,
    waitingSince: new Date((Date.parse(startedAt) + NOW_MS) / 2).toISOString(),
  };
  if (choices) {
    return {
      ...ask,
      kind: "question",
      choices: choices.map((label, index) => ({ id: String(index), label })),
    };
  }
  return {
    ...ask,
    kind: "approval",
    choices: [
      { id: "allow-once", label: "Allow" },
      { id: "reject-once", label: "Not now" },
    ],
  };
}

export function session(seed: SessionSeed): FleetSession {
  const { on, parent, age, choices, provider = "claude", project = "checkout-web", ...rest } = seed;
  const startedAt = minutesAgo(age);
  return {
    ...rest,
    computerId: on.id,
    parentId: parent ?? null,
    project,
    provider,
    species: speciesOf(provider),
    state: seed.state ?? "working",
    startedAt,
    ...(seed.state === "needs_you"
      ? { interaction: interactionOf({ id: seed.id, startedAt }, choices) }
      : {}),
    ...(seed.alwaysOn ? { look: lookOf(seed.title), body: bodyLookOf(seed.title) } : {}),
  };
}

export function message(
  from: string,
  to: string,
  kind: FleetMessage["kind"],
  ageSeconds: number
): FleetMessage {
  return { id: `${from}>${to}@${ageSeconds}`, from, to, kind, ageSeconds };
}

export function ready(
  computers: readonly FleetComputer[],
  sessions: readonly FleetSession[],
  messages: readonly FleetMessage[] = []
): FleetSnapshot {
  return { computers, sessions, messages, status: "ready" };
}

function remote(name: string, link: FleetComputerLink = "online"): FleetComputer {
  const fixture: ComputerFixture | undefined = COMPUTERS_PRO.find(item => item.name === name);
  if (!fixture) throw new Error(`No computer fixture named ${name}`);
  return {
    id: fixture.id,
    name: fixture.name,
    ...machineOf(fixture.name),
    link,
    ...(link === "online" ? {} : { lastSeen: fixture.lastConnectedLabel }),
  };
}

function online(id: string, name: string): FleetComputer {
  return { id, name, ...machineOf(name), link: "online" };
}

export const MACBOOK: FleetComputer = { ...online("local", LOCAL_COMPUTER.name), local: true };
export const STUDIO = remote("studio");
export const DEVBOX = remote("devbox");
export const MINI_BUILD = remote("mini-build");
export const HETZNER = remote("hetzner-eu");
export const OLD_LAPTOP = online("cmp_old_laptop", "old-laptop");
export const GPU_VM = remote("gpu-vm");
export const WORKSTATION: FleetComputer = {
  ...remote("workstation", "offline"),
  lastSeen: "2 hours ago",
};

// The names that the sessions volume fixture uses for its extra computers.
export const CI_RUNNER = online("cmp_scale_0", "ci-runner-01");
export const MAC_MINI = online("cmp_scale_1", "mac-mini-02");
export const STAGING = online("cmp_scale_2", "staging-eu");
export const BUILD_FARM = online("cmp_scale_3", "build-farm-03");
export const QA_LINUX = online("cmp_scale_4", "qa-linux-04");

export function withLink(
  computer: FleetComputer,
  link: FleetComputerLink,
  lastSeen: string
): FleetComputer {
  return { ...computer, link, lastSeen };
}
