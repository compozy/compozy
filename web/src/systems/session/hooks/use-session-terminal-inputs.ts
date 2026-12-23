import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import {
  rejectTerminalInputRequest,
  terminalInputLateOutcome,
  terminalInputRequestsQuery,
  terminalScope,
  useSessionTerminals,
  useTerminalInputAnswer,
  type TerminalInputRequest,
} from "@/systems/terminal/parts";

import { requestSessionComposerFocus } from "../lib/session-composer-focus";
import {
  sessionTerminalInputNote,
  syncSessionTerminalInputs,
  type SessionTerminalInput,
  type SessionTerminalInputNote,
  type SessionTerminalInputState,
} from "../lib/session-terminal-input";
import {
  requestSessionTerminalInputFocus,
  sessionTerminalInputMayPassFocus,
} from "../lib/session-terminal-input-focus";

export interface SessionTerminalInputScope {
  /** The project of the session, or the User selector. */
  workspaceId: string;
  profile: string;
  computerId: ComputerId;
}

/**
 * The terminal requests of one session and its subagents, from the first prompt to the line that
 * says how each one ended. The typed answer passes through `answer` and is kept nowhere.
 */
export function useSessionTerminalInputs({
  scope,
  sessionId,
  enabled,
}: {
  scope: SessionTerminalInputScope;
  sessionId: string;
  enabled: boolean;
}) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const { terminals, requests } = useSessionTerminals(scope, sessionId, { enabled });
  const requestsQuery = terminalInputRequestsQuery(
    terminalScope(scope.workspaceId, scope.profile, false, scope.computerId)
  );
  const projection = useQuery({ ...requestsQuery, enabled });
  const [shown, setShown] = useState<readonly SessionTerminalInput[]>([]);

  const programs = new Map(
    terminals.map(({ terminal }) => [terminal.id, terminal.foreground?.command])
  );
  const live = requests.map(request => ({
    request,
    program: programs.get(request.terminal_id),
  }));
  // Adjusting state in render keeps the first paint of a request and of its last line in step.
  const items = syncSessionTerminalInputs(shown, live, projection.data?.resolved ?? []);
  if (items !== shown) setShown(items);

  const move = (requestId: string, state: SessionTerminalInputState) =>
    setShown(previous =>
      previous.map(item => (item.request.id === requestId ? { ...item, state } : item))
    );
  const settle = (requestId: string, note: SessionTerminalInputNote) => {
    // The field leaves the screen, so the caret goes to the next question or to the composer.
    if (sessionTerminalInputMayPassFocus(requestId)) {
      const next = items.find(
        item => item.state.kind === "waiting" && item.request.id !== requestId
      );
      if (next) requestSessionTerminalInputFocus(sessionId, next.request.id);
      else requestSessionComposerFocus(sessionId);
    }
    move(requestId, { kind: "settled", note });
  };
  const reread = () =>
    queryClient.invalidateQueries({ queryKey: requestsQuery.queryKey, exact: true });

  const delivery = useTerminalInputAnswer(scope.workspaceId, {
    computerId: scope.computerId,
    onSuccess: request => {
      settle(request.id, "sent");
      return reread();
    },
    onLate: (request, outcome) => {
      settle(request.id, sessionTerminalInputNote(outcome));
      void reread();
    },
    // The daemon's own words stay out: this toast must never carry a part of an answer.
    onError: (_error, request) => {
      move(request.id, { kind: "waiting" });
      toast.error(m.terminal_input_not_sent({}, { locale }));
    },
  });
  const refusal = useMutation({
    mutationFn: (request: TerminalInputRequest) =>
      rejectTerminalInputRequest(
        scope.workspaceId,
        request.terminal_id,
        request.id,
        "Rejected by the operator",
        { profile: request.profile_name },
        undefined,
        scope.computerId
      ),
    onSuccess: (_result, request) => settle(request.id, "refused"),
    onError: (error, request) => {
      const outcome = terminalInputLateOutcome(error);
      if (outcome !== null) {
        settle(request.id, sessionTerminalInputNote(outcome));
        return;
      }
      move(request.id, { kind: "waiting" });
      toast.error(
        request.source === "detected"
          ? m.terminal_input_not_stopped({}, { locale })
          : m.terminal_input_not_declined({}, { locale })
      );
    },
    onSettled: reread,
  });

  return {
    items: enabled ? items.filter(item => item.state.kind !== "left") : [],
    terminals,
    answer: (request: TerminalInputRequest, value: string) => {
      move(request.id, { kind: "sending" });
      delivery.mutate({ request, value });
    },
    refuse: (request: TerminalInputRequest) => {
      move(request.id, { kind: "sending" });
      refusal.mutate(request);
    },
    leave: (requestId: string) => move(requestId, { kind: "left" }),
  };
}
