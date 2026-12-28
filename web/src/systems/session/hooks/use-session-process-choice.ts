import type { QueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";

import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import { sessionProcessPorts, sessionsRunningProcesses } from "../lib/session-processes";
import { sessionOwnerKeyFor } from "../lib/session-row-ref";
import type { SessionTrees } from "../lib/session-tree";
import type { SessionPayload } from "../types";
import { loadSessionProcessChoice, sessionArchiveChoiceState } from "./session-lifecycle-helpers";
import type { SessionBatchAdmission } from "./use-session-batch-admission";
import type {
  SessionLifecycleAction,
  SessionProcessChoice,
  SessionProcessChoiceConfirmation,
} from "./session-lifecycle-types";

/** One stop or archive that reads its targets, or waits for the operator's answer. */
interface ProcessAsk {
  id: number;
  rowKeys: readonly string[];
  question: SessionProcessChoice | null;
}

const NO_ASKS: readonly ProcessAsk[] = [];

/**
 * Stop and archive ask about running processes and eligible children.
 * The daemon keeps processes by default. Single rows read side by side, and
 * their questions come one after the other.
 */
export function useSessionProcessChoice(options: {
  queryClient: QueryClient;
  pendingAction: SessionLifecycleAction | null;
  batchRunning: SessionBatchAdmission;
  cancelDeletePrepare: () => void;
}) {
  const { queryClient, pendingAction, batchRunning, cancelDeletePrepare } = options;
  const [asks, setAsks] = useState(NO_ASKS);
  const [archiveChildren, setArchiveChildren] = useState(true);
  // The asks of this turn, for two actions that arrive before a render.
  const openAsks = useRef(NO_ASKS);
  const lastAsk = useRef(0);
  const publish = (next: readonly ProcessAsk[]) => {
    openAsks.current = next;
    setAsks(next);
  };
  const settle = (id: number) => {
    const question = openAsks.current.find(ask => ask.id === id)?.question ?? null;
    // The next question starts with its children included.
    if (question !== null) setArchiveChildren(true);
    publish(openAsks.current.filter(ask => ask.id !== id));
  };

  const askAboutProcesses = (
    action: "stop" | "archive",
    sessions: readonly SessionPayload[],
    run: (
      processes?: SessionProcessPolicy,
      readErrors?: ReadonlyMap<string, unknown>,
      trees?: SessionTrees
    ) => void
  ) => {
    const rowKeys = sessions.map(session => sessionOwnerKeyFor(session));
    if (
      sessions.length === 0 ||
      pendingAction !== null ||
      batchRunning.held() ||
      !asksAdmit(openAsks.current, rowKeys)
    ) {
      return;
    }
    cancelDeletePrepare();
    const id = ++lastAsk.current;
    const isCurrent = () => openAsks.current.some(ask => ask.id === id);
    publish([...openAsks.current, { id, rowKeys, question: null }]);
    void loadSessionProcessChoice(
      queryClient,
      action,
      sessions,
      run,
      question =>
        question === null ? settle(id) : publish(withQuestion(openAsks.current, id, question)),
      isCurrent
    ).finally(() => {
      // A read that failed without a question has nothing more to wait for.
      if (openAsks.current.some(ask => ask.id === id && ask.question === null)) settle(id);
    });
  };

  const asked = asks.find(ask => ask.question !== null);
  const processChoice = asked?.question ?? null;
  const { archiveChoice, processTargets } = sessionArchiveChoiceState(
    processChoice,
    archiveChildren,
    setArchiveChildren
  );

  const processDialog: SessionProcessChoiceConfirmation = {
    open: processChoice !== null,
    action: processChoice?.action ?? "stop",
    sessionCount: processChoice?.sessions.length ?? 0,
    processCount: sessionsRunningProcesses(processTargets),
    ports: processTargets.flatMap(session => sessionProcessPorts(session)),
    childSessions: archiveChoice,
    onOpenChange: open => {
      if (!open && asked) settle(asked.id);
    },
    onChoose: (processes, includeChildren) => {
      if (!asked || !processChoice) return;
      const unread = processChoice.read?.pending === true;
      if (unread && !(processChoice.action === "stop" && includeChildren === false)) return;
      settle(asked.id);
      processChoice.run(processes, includeChildren ?? archiveChoice?.included ?? false);
    },
  };

  return {
    askAboutProcesses,
    processDialog,
    /** The single rows whose details are read now, before their action or question. */
    checkingIds: asks.flatMap(ask =>
      ask.question === null && ask.rowKeys.length === 1 ? ask.rowKeys : []
    ),
  };
}

/** One row at a time joins reads in progress. An open question or a selection waits alone. */
function asksAdmit(asks: readonly ProcessAsk[], rowKeys: readonly string[]): boolean {
  if (asks.length === 0) return true;
  if (rowKeys.length > 1) return false;
  return asks.every(
    ask => ask.question === null && ask.rowKeys.length === 1 && ask.rowKeys[0] !== rowKeys[0]
  );
}

/** A new question goes behind the open ones. An update of an open question keeps its place. */
function withQuestion(
  asks: readonly ProcessAsk[],
  id: number,
  question: SessionProcessChoice
): readonly ProcessAsk[] {
  const ask = asks.find(candidate => candidate.id === id);
  if (!ask) return asks;
  if (ask.question !== null) {
    return asks.map(candidate => (candidate.id === id ? { ...candidate, question } : candidate));
  }
  return [...asks.filter(candidate => candidate.id !== id), { ...ask, question }];
}
