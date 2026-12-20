import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import {
  fetchComponentToolApproval,
  resolveComponentToolApproval,
  type ComponentToolApprovalDecision,
} from "../adapters/session-component-api";
import {
  componentApprovalOutcome,
  settleComponentApproval,
  toastComponentActionFailure,
} from "../lib/component-actions";
import { sessionComponentApprovalOptions } from "../lib/session-component-query-options";
import type { SessionComponentScope } from "./use-session-component-scope";

/** A tool approval a component action opened (`202` with `approval_id`). */
export interface ComponentActionApprovalRequest {
  approvalId: string;
  /** The action title, for example "Assign to me". */
  title: string;
}

function reportApproval(
  outcome: ReturnType<typeof componentApprovalOutcome>,
  title: string,
  locale: Locale = getLocale()
): void {
  if (outcome === null) return;
  if (outcome.tone === "success") toast.success(outcome.message, { description: title });
  else
    toast.error(m.session_actions_couldnt_run_title({ title }, { locale }), {
      description: outcome.message,
    });
}

/**
 * The approval dialog of one component tool action. Approving resolves the ticket on the
 * session's computer and reads it until the tool finishes; the outcome shows as a toast and the
 * dialog closes. Denying closes it without running the tool.
 */
export function useComponentActionApproval(
  scope: SessionComponentScope,
  request: ComponentActionApprovalRequest,
  onClose: () => void
) {
  const locale = useLocale();

  const profile = scope.profile || undefined;
  const queryClient = useQueryClient();
  const approvalOptions = sessionComponentApprovalOptions(
    scope.workspaceId,
    scope.sessionId,
    scope.profile,
    request.approvalId,
    scope.computerId
  );
  const query = useQuery(approvalOptions);
  const decision = useMutation({
    mutationFn: async (outcome: ComponentToolApprovalDecision) => {
      const status = await resolveComponentToolApproval(
        request.approvalId,
        profile,
        outcome,
        scope.computerId
      );
      if (outcome !== "approved") return status;
      return settleComponentApproval(status, () =>
        fetchComponentToolApproval(request.approvalId, profile, undefined, scope.computerId)
      );
    },
    onSuccess: status =>
      reportApproval(componentApprovalOutcome(status, locale), request.title, locale),
    onError: error => toastComponentActionFailure(request.title, error, locale),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: approvalOptions.queryKey });
      onClose();
    },
  });
  const status = query.data;
  const canDecide = status?.approval_status === "pending" && !decision.isPending;
  return {
    canDecide,
    isPending: decision.isPending,
    loading: query.isPending,
    note:
      status && status.approval_status !== "pending"
        ? (componentApprovalOutcome(status, locale)?.message ??
          m.session_actions_denied_the_action_did_not_run({}, { locale }))
        : m.session_actions_this_action_runs_an_extension_tool_and_needs({}, { locale }),
    error: query.error?.message ?? null,
    decide: (outcome: ComponentToolApprovalDecision) => {
      if (canDecide) decision.mutate(outcome);
    },
  };
}
