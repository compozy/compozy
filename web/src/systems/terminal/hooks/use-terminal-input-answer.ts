import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import { answerTerminalInputRequest } from "../adapters/terminal-api";
import { terminalInputLateOutcome } from "../lib/terminal-input-settled";
import type { TerminalInputOutcome, TerminalInputRequest } from "../types";

export interface AnswerTerminalInputArgs {
  request: TerminalInputRequest;
  value: string;
}

/**
 * Delivers an answer without putting the typed bytes in TanStack's mutation
 * cache. This command has no cached read model or mutation state, so the secret
 * stays in the call closure and disappears when the request settles.
 */
export function useTerminalInputAnswer(
  workspaceId: string,
  options: {
    computerId?: ComputerId;
    onSuccess: (request: TerminalInputRequest) => void | Promise<void>;
    /** The request ended before this answer arrived. Without a handler it counts as done. */
    onLate?: (request: TerminalInputRequest, outcome: TerminalInputOutcome) => void;
    onError: (error: Error, request: TerminalInputRequest) => void;
  }
) {
  const locale = useLocale();

  return {
    mutate: ({ request, value }: AnswerTerminalInputArgs) => {
      const delivery = isRemoteComputerId(options.computerId)
        ? answerTerminalInputRequest(
            workspaceId,
            request.terminal_id,
            request.id,
            value,
            { profile: request.profile_name },
            undefined,
            options.computerId
          )
        : answerTerminalInputRequest(workspaceId, request.terminal_id, request.id, value, {
            profile: request.profile_name,
          });
      void delivery
        .then(
          () => options.onSuccess(request),
          error => {
            const outcome = terminalInputLateOutcome(error);
            if (outcome === null) throw error;
            return options.onLate ? options.onLate(request, outcome) : options.onSuccess(request);
          }
        )
        .catch(error => {
          options.onError(
            error instanceof Error ? error : new Error(m.terminal_failed_to_answer({}, { locale })),
            request
          );
        });
    },
  };
}
