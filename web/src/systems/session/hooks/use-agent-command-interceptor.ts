import { useCallback } from "react";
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

function mismatchMessage(addressed: string, actual: string): string {
  return `command_agent_mismatch: @${addressed} is not this session's agent (${actual}).`;
}

function receiptMessage(advertised: boolean): string {
  return advertised ? "Command accepted." : "Sent (not advertised).";
}

function describeFailure(error: unknown): string {
  if (error instanceof Error && error.message.trim().length > 0) return error.message;
  return "The agent command was refused.";
}

function submitAgentCommand(
  options: AgentCommandInterceptorOptions,
  command: AgentCommandMessage
): Promise<boolean> {
  if (command.agent !== options.agentName) {
    toast.error(mismatchMessage(command.agent, options.agentName));
    return Promise.resolve(false);
  }
  return invokeSessionCommand(
    options.workspaceId,
    options.sessionId,
    command.name,
    {
      args: command.args,
      message_id: createClientId(),
      idempotency_key: createClientId(),
    },
    undefined,
    options.computerId
  )
    .then(receipt => {
      toast.success(receiptMessage(receipt.advertised));
      return true;
    })
    .catch((error: unknown) => {
      toast.error(describeFailure(error));
      return false;
    });
}

/**
 * Claims the whole-message `@agent:"command args"` syntax before it reaches the
 * composer. The daemon never reinterprets the text: a claimed submission goes
 * to the command endpoint, and a mismatched agent or refusal keeps it unsent.
 */
export function useAgentCommandInterceptor(
  options: AgentCommandInterceptorOptions
): SessionComposerSubmitInterceptor {
  const { workspaceId, sessionId, agentName } = options;
  const computerId = useCurrentComputerId(options.computerId);
  const claims = useCallback((text: string) => parseAgentCommandMessage(text) !== null, []);
  const submit = useCallback(
    ({ text }: { text: string; attachmentCount: number }) => {
      const command = parseAgentCommandMessage(text);
      if (!command) return false;
      return submitAgentCommand({ workspaceId, sessionId, agentName, computerId }, command);
    },
    [agentName, computerId, sessionId, workspaceId]
  );
  return { claims, submit };
}
