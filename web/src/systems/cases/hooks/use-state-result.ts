/** Writes and withdraws the result that the operator states. The state always comes from a new read. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useRef, type RefObject } from "react";

import { toast } from "@compozy/ui";

import { createClientId } from "@/lib/client-id";
import { useProfileReadScope, type ProfileMutationScopeParams } from "@/systems/profiles";

import {
  CasesApiError,
  stateCaseOutcome,
  withdrawCaseOutcome,
  type Statement,
} from "../adapters/cases-api";
import { outcomeLabel } from "../lib/labels";
import { caseKeys } from "../lib/query-options";
import type { Case, CaseOutcome, StatementKind } from "../types";

/** The case, its pages, its events and the lists all show the statement, so all read again. */
const readAgain = (client: QueryClient) => client.invalidateQueries({ queryKey: caseKeys.all });

/** A refusal says what happened. Anything else, a lost network included, gets `fallback`. */
function refusalText(error: unknown, fallback: string, locale: Locale): string {
  const status = error instanceof CasesApiError ? error.status : 0;
  if (status === 403) return m.cases_result_denied({}, { locale });
  if (status === 404) return m.cases_result_gone({}, { locale });
  if (status === 409) return m.cases_result_conflict({}, { locale });
  return fallback;
}

/**
 * Takes back `stated` and nothing newer: the daemon compares the time of the statement in the same
 * write. Outside React on purpose, so Undo works after the case screen closed.
 */
async function withdrawStatement(
  client: QueryClient,
  caseId: string,
  scope: ProfileMutationScopeParams,
  stated: CaseOutcome,
  locale: Locale
): Promise<boolean> {
  try {
    const { withdrawn, outcome } = await withdrawCaseOutcome(caseId, scope, stated.at);
    await readAgain(client);
    if (withdrawn) {
      toast.success(m.cases_result_withdrawn({}, { locale }));
      return true;
    }
    const nothing = outcome ? m.cases_result_newer : m.cases_result_none;
    toast.info(nothing({}, { locale }));
    return false;
  } catch (error) {
    const fallback = m.cases_result_withdraw_failed({}, { locale });
    toast.error(refusalText(error, fallback, locale));
    return false;
  }
}

/** Runs one write. A call while another runs does nothing and resolves to false. */
async function oneAtATime(
  busy: RefObject<boolean>,
  write: () => Promise<boolean>
): Promise<boolean> {
  if (busy.current) return false;
  busy.current = true;
  try {
    return await write();
  } finally {
    busy.current = false;
  }
}

export function useStateResult({ id: caseId, profile_name: owner }: Case) {
  const locale = useLocale();
  const client = useQueryClient();
  const { destination } = useProfileReadScope();
  // Every profile can be on screen, and a statement belongs to the profile of the case.
  const scope = { profile: owner ?? destination };
  // One key for each intention: a retry keeps it, other content gets a new one.
  const intention = useRef<(Statement & { sent: boolean }) | null>(null);
  const busy = useRef(false);
  const mutation = useMutation({
    mutationFn: (statement: Statement) => stateCaseOutcome(caseId, scope, statement),
    onSuccess: () => readAgain(client),
    retry: false,
  });

  /** Resolves to true when the statement stands. A second call while one runs sends nothing. */
  const state = (kind: StatementKind, note: string) =>
    oneAtATime(busy, async () => {
      const text = note.trim();
      const kept = intention.current;
      const next =
        kept && kept.kind === kind && kept.note === text
          ? kept
          : { kind, note: text, idempotency_key: createClientId(), sent: false };
      const retried = next.sent;
      intention.current = { ...next, sent: true };
      const saved = await mutation
        .mutateAsync({ kind, note: text, idempotency_key: next.idempotency_key })
        .catch((error: unknown) => {
          // A used key can never carry this content, so the next try needs another one.
          if (error instanceof CasesApiError && error.status === 409) intention.current = null;
          return null;
        });
      if (!saved) return false;
      intention.current = null;
      const { created, outcome } = saved;
      if (!outcome || (!created && !retried)) {
        toast.info(m.cases_result_already({}, { locale }));
        return true;
      }
      toast.success(m.cases_result_saved({ result: outcomeLabel(outcome, locale) }, { locale }), {
        action: {
          label: m.cases_undo({}, { locale }),
          onClick: () => void withdrawStatement(client, caseId, scope, outcome, locale),
        },
      });
      return true;
    });

  const withdraw = (stated: CaseOutcome) =>
    oneAtATime(busy, () => withdrawStatement(client, caseId, scope, stated, locale));

  const error = mutation.isError
    ? refusalText(mutation.error, m.cases_result_failed({}, { locale }), locale)
    : null;

  return { state, withdraw, saving: mutation.isPending, error, clearError: mutation.reset };
}
