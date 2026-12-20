import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { resolvePendingToolApproval } from "../adapters/cmd-palette-api";
import { cmdPaletteApprovalOptions } from "../lib/cmd-palette-query-options";
import type {
  CmdPaletteApprovalDecision,
  CmdPaletteApprovalStatus,
} from "../lib/cmd-palette-types";
import type { CmdPaletteApprovalIntent } from "../stores/cmd-palette-execution-store";

/** The note's sentence for a status; `null` while there is no status to speak of. */
function approvalMessage(
  status: CmdPaletteApprovalStatus | undefined,
  locale: Locale = getLocale()
): string | null {
  if (!status) return null;
  switch (status.approval_status) {
    case "denied":
      return m.shell_commands_command_denied_the_command_did_not_run({}, { locale });
    case "timeout":
      return m.shell_commands_approval_expired_the_command_did_not_run({}, { locale });
    case "canceled":
      return m.shell_commands_approval_canceled_the_command_did_not_run({}, { locale });
    case "pending":
      return m.shell_commands_this_command_needs_your_approval({}, { locale });
  }
  switch (status.execution_status) {
    case "completed":
      return m.shell_commands_command_finished({}, { locale });
    case "failed":
      return m.shell_commands_command_failed({}, { locale });
    case "uncertain":
      return m.shell_commands_the_commands_result_could_not_be_confirmed({}, { locale });
    default:
      return m.shell_commands_approved_waiting_for_the_command_to_finish({}, { locale });
  }
}

function approvalFailureMessage(error: unknown): string | undefined {
  if (error === null || typeof error !== "object") return undefined;
  const message = Reflect.get(error, "message");
  return typeof message === "string" ? message : undefined;
}

export function useCmdPaletteApproval(approval: CmdPaletteApprovalIntent) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const options = cmdPaletteApprovalOptions(approval.profile, approval.id);
  const query = useQuery(options);
  const decision = useMutation({
    mutationFn: (outcome: CmdPaletteApprovalDecision) =>
      resolvePendingToolApproval(approval.profile, approval.id, outcome),
    onSuccess: status => queryClient.setQueryData(options.queryKey, status),
    onSettled: () => queryClient.invalidateQueries({ queryKey: options.queryKey }),
  });
  const status = query.data;
  const canDecide = status?.approval_status === "pending" && !decision.isPending && !query.isError;
  const isRunning =
    status?.approval_status === "approved" && status.execution_status === "dispatching";
  const error = decision.error ?? query.error;
  return {
    canDecide,
    isPending: decision.isPending || query.isPending || isRunning,
    /**
     * The status has not been read yet, so there is no sentence to show: the surface holds the
     * note's place with a placeholder. A failed read is not loading; it has the `error` instead.
     */
    loading: query.isPending,
    message: approvalMessage(status, locale),
    error:
      error?.message ??
      (status?.execution_status === "failed" ? approvalFailureMessage(status.error) : null),
    decide: (outcome: CmdPaletteApprovalDecision) => {
      if (canDecide) decision.mutate(outcome);
    },
  };
}
