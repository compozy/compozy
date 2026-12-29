/** The snapshot of one state and the changes that the owner makes to it on this screen. */
import { useState } from "react";

import { answersOf } from "../../stage/answers";
import type { FleetComputer, FleetSession, FleetSnapshot } from "../../contract";

export interface FleetData {
  snapshot: FleetSnapshot;
  /** True when the owner took the first answer. For the transcript of the session. */
  answers: ReadonlyMap<string, boolean>;
  answer: (sessionId: string, allowed: boolean) => void;
  /** Connects a computer again. Its sessions continue. */
  reconnect: (computerId: string) => void;
  /** Starts a paused always-on agent again. */
  resume: (sessionId: string) => void;
  startSession: () => string | null;
}

interface Changes {
  answers: ReadonlyMap<string, boolean>;
  back: ReadonlySet<string>;
  resumed: ReadonlySet<string>;
  started: readonly FleetSession[];
}

/** The next clock time of the example day at which every agent checks. */
const NEXT_CHECK = "15:00";
const NONE: Changes = { answers: new Map(), back: new Set(), resumed: new Set(), started: [] };

function activityAfter(session: FleetSession, first: boolean): string {
  if (session.answers) return `Continues with ${answersOf(session)[first ? 0 : 1]}`;
  return first ? "Continues with your answer" : "Looks for another way";
}

function apply(base: FleetSnapshot, { answers, back, resumed, started }: Changes): FleetSnapshot {
  if ([answers.size, back.size, resumed.size, started.length].every(size => size === 0))
    return base;
  return {
    ...base,
    computers: base.computers.map((computer): FleetComputer => {
      if (!back.has(computer.id)) return computer;
      const { lastSeen: _, ...rest } = computer;
      return { ...rest, link: "online" };
    }),
    sessions: [...base.sessions, ...started].map((session): FleetSession => {
      const answer = answers.get(session.id);
      if (answer !== undefined) {
        const { question: _question, ...rest } = session;
        return {
          ...rest,
          state: "working",
          activity: activityAfter(session, answer),
        };
      }
      if (session.alwaysOn?.pausedReason) {
        if (!resumed.has(session.id)) return session;
        return { ...session, state: "idle", alwaysOn: { nextCheck: NEXT_CHECK } };
      }
      if (session.state === "asleep" && back.has(session.computerId)) {
        return { ...session, state: session.alwaysOn ? "idle" : "working" };
      }
      return session;
    }),
  };
}

export function useFleetData(base: FleetSnapshot): FleetData {
  const [changes, setChanges] = useState<Changes>(NONE);
  return {
    snapshot: apply(base, changes),
    answers: changes.answers,
    answer: (sessionId, allowed) =>
      setChanges(now => ({ ...now, answers: new Map(now.answers).set(sessionId, allowed) })),
    reconnect: computerId =>
      setChanges(now => ({ ...now, back: new Set(now.back).add(computerId) })),
    resume: sessionId =>
      setChanges(now => ({ ...now, resumed: new Set(now.resumed).add(sessionId) })),
    startSession: () => {
      const computer = base.computers.find(item => item.link === "online");
      if (!computer) return null;
      const id = `new-${changes.started.length + 1}`;
      const session: FleetSession = {
        id,
        title: "New session",
        computerId: computer.id,
        parentId: null,
        project: "checkout-web",
        provider: "claude",
        species: "robot",
        state: "idle",
        activity: "Waits for your first message",
        startedAt: new Date().toISOString(),
      };
      setChanges(now => ({ ...now, started: [...now.started, session] }));
      return id;
    },
  };
}
