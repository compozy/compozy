import type { FleetComputer, FleetSession, FleetSnapshot } from "../../contract";

export const MACBOOK: FleetComputer = {
  id: "macbook",
  name: "macbook",
  device: "macbook",
  model: "MacBook Pro",
  link: "online",
};

export const STUDIO: FleetComputer = {
  id: "studio",
  name: "studio",
  device: "mac-studio",
  model: "Mac Studio",
  link: "online",
};

/** A session that asks to run a command. */
export function asking(
  id: string,
  { computerId = MACBOOK.id, minute = 0, ...rest }: Partial<FleetSession> & { minute?: number } = {}
): FleetSession {
  return {
    id,
    title: id,
    computerId,
    parentId: null,
    project: "checkout-web",
    provider: "claude",
    species: "robot",
    state: "needs_you",
    activity: "Waits for an answer",
    question: `Run the tests of ${id}?`,
    interaction: {
      id: `${id}-question`,
      kind: "approval",
      choices: [
        { id: "allow", label: "Allow" },
        { id: "reject", label: "Not now" },
      ],
    },
    startedAt: new Date(Date.UTC(2026, 11, 28, 12, minute)).toISOString(),
    ...rest,
  };
}

export function fleet(
  computers: readonly FleetComputer[],
  sessions: readonly FleetSession[]
): FleetSnapshot {
  return { computers, sessions, messages: [], status: "ready" };
}
