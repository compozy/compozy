import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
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
}

/** The identity key of one logical submission: its command name and verbatim arguments. */
function admissionKey(command: AgentCommandMessage): string {
  return `${command.name}\u0000${command.args}`;
}

function mismatchMessage(addressed: string, actual: string, locale: Locale = getLocale()): string {
  return m.session_actions_command_agent_mismatch_addressed_is_not_this_sessions(
    {
      addressed,
      actual,
    },
    { locale }
  );
}

function receiptMessage(advertised: boolean, locale: Locale = getLocale()): string {
  return advertised
    ? m.session_actions_command_accepted({}, { locale })
    : m.session_actions_sent_not_advertised({}, { locale });
}

function attachmentsRefusedMessage(locale: Locale = getLocale()): string {
  return m.session_actions_agent_commands_cant_include_files_send_the_command({}, { locale });
}

function describeFailure(error: unknown, locale: Locale = getLocale()): string {
  if (error instanceof Error && error.message.trim().length > 0) return error.message;
  return m.session_actions_the_agent_command_was_refused({}, { locale });
}

function newAdmission(): AgentCommandAdmission {
  return { messageId: createClientId(), idempotencyKey: createClientId() };
}

/**
 * Claims the whole-message `@agent:"command args"` syntax before it reaches the
 * composer. The daemon never reinterprets the text: a claimed submission goes
 * to the command endpoint, and a mismatched agent or refusal keeps it unsent.
 *
 * An uncertain attempt — one whose response never arrived — keeps its admission
 * identity: the operator's retry is the same logical submission, so the daemon
 * replays it instead of admitting a second turn. A genuinely new command text
 * takes a new identity. Each unresolved command keeps its own identity, so the
 * success of one never drops another's.
 */
export function useAgentCommandInterceptor(
  options: AgentCommandInterceptorOptions
): SessionComposerSubmitInterceptor {
  const locale = useLocale();

  const { workspaceId, sessionId, agentName } = options;
  const computerId = useCurrentComputerId(options.computerId);
  const pendingAdmissions = useRef(new Map<string, AgentCommandAdmission>());
  const claims = useCallback((text: string) => parseAgentCommandMessage(text) !== null, []);
  const submit = useCallback(
    ({ text, attachmentCount }: { text: string; attachmentCount: number }) => {
      const command = parseAgentCommandMessage(text);
      if (!command) return false;
      if (command.agent !== agentName) {
        toast.error(mismatchMessage(command.agent, agentName, locale));
        return false;
      }
      // A command carries text only: an attached file would stay staged while
      // the command left, so the submission is refused before it is invoked.
      if (attachmentCount > 0) {
        toast.error(attachmentsRefusedMessage(locale));
        return false;
      }
      const key = admissionKey(command);
      const admission = pendingAdmissions.current.get(key) ?? newAdmission();
      pendingAdmissions.current.set(key, admission);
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
          pendingAdmissions.current.delete(key);
          toast.success(receiptMessage(receipt.advertised, locale));
          return true;
        })
        .catch((error: unknown) => {
          toast.error(describeFailure(error, locale));
          return false;
        });
    },
    [agentName, computerId, sessionId, workspaceId, locale]
  );
  return { claims, submit };
}
