import { useCallback, useRef } from "react";
import { toast } from "@compozy/ui";

import type { SessionComposerSubmitInterceptor } from "@/components/assistant-ui/session-composer";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { createClientId } from "@/lib/client-id";
import type { ComputerId } from "@/lib/computer-scope";

import { parseAgentCommandMessage, type AgentCommandMessage } from "../lib/agent-command-syntax";
import { invokeSessionCommand } from "../adapters/session-command-api";

interface AgentCommandInterceptorOptions {
  workspaceId: string;
  sessionId: string;
  /** Canonical slug of the agent owning this session. */
  agentName: string;
  /**
   * Computer owning the session. Remote sessions must invoke their own daemon, so this
   * falls back to the ambient computer scope only when the session is not stamped.
   */
  computerId?: ComputerId;
}

/**
 * The admission identity of one logical submission. The daemon admits a command
 * by this pair, so a retry after a lost response replays the same turn instead
 * of starting a second one.
 */
interface AgentCommandAdmission {
  messageId: string;
  idempotencyKey: string;
  /** The command text this identity was minted for. */
  command: string;
}

/** The identity key of one logical submission: its command name and verbatim arguments. */
function admissionKey(command: AgentCommandMessage): string {
  return `${command.name}\u0000${command.args}`;
}

function mismatchMessage(addressed: string, actual: string): string {
  return `command_agent_mismatch: @${addressed} is not this session's agent (${actual}).`;
}

function receiptMessage(advertised: boolean): string {
  return advertised ? "Command accepted." : "Sent (not advertised).";
}

function attachmentsRefusedMessage(): string {
  return "Agent commands can't include files. Send the command alone.";
}

function describeFailure(error: unknown): string {
  if (error instanceof Error && error.message.trim().length > 0) return error.message;
  return "The agent command was refused.";
}

function newAdmission(command: string): AgentCommandAdmission {
  return { messageId: createClientId(), idempotencyKey: createClientId(), command };
}

/**
 * Claims the whole-message `@agent:"command args"` syntax before it reaches the
 * composer. The daemon never reinterprets the text: a claimed submission goes
 * to the command endpoint, and a mismatched agent or refusal keeps it unsent.
 *
 * An uncertain attempt — one whose response never arrived — keeps its admission
 * identity: the operator's retry is the same logical submission, so the daemon
 * replays it instead of admitting a second turn. A genuinely new command text
 * takes a new identity.
 */
export function useAgentCommandInterceptor(
  options: AgentCommandInterceptorOptions
): SessionComposerSubmitInterceptor {
  const { workspaceId, sessionId, agentName } = options;
  const computerId = useCurrentComputerId(options.computerId);
  const pendingAdmission = useRef<AgentCommandAdmission | null>(null);
  const claims = useCallback((text: string) => parseAgentCommandMessage(text) !== null, []);
  const submit = useCallback(
    ({ text, attachmentCount }: { text: string; attachmentCount: number }) => {
      const command = parseAgentCommandMessage(text);
      if (!command) return false;
      if (command.agent !== agentName) {
        toast.error(mismatchMessage(command.agent, agentName));
        return false;
      }
      // A command carries text only: an attached file would stay staged while
      // the command left, so the submission is refused before it is invoked.
      if (attachmentCount > 0) {
        toast.error(attachmentsRefusedMessage());
        return false;
      }
      const unresolved = pendingAdmission.current;
      const key = admissionKey(command);
      const admission = unresolved && unresolved.command === key ? unresolved : newAdmission(key);
      pendingAdmission.current = admission;
      return invokeSessionCommand(
        workspaceId,
        sessionId,
        command.name,
        {
          args: command.args,
          message_id: admission.messageId,
          idempotency_key: admission.idempotencyKey,
        },
        undefined,
        computerId
      )
        .then(receipt => {
          pendingAdmission.current = null;
          toast.success(receiptMessage(receipt.advertised));
          return true;
        })
        .catch((error: unknown) => {
          toast.error(describeFailure(error));
          return false;
        });
    },
    [agentName, computerId, sessionId, workspaceId]
  );
  return { claims, submit };
}
