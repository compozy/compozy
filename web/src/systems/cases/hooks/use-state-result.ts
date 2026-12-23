/** Writes and withdraws the result that the operator states. The state always comes from a new read. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useRef } from "react";

import { toast } from "@compozy/ui";

import { createClientId } from "@/lib/client-id";

import {
  CasesApiError,
  fetchCase,
  stateCaseOutcome,
  withdrawCaseOutcome,
  type Statement,
} from "../adapters/cases-api";
import { outcomeLabel } from "../lib/labels";
import { caseKeys } from "../lib/query-options";
import { operatorStatement, sameStatement } from "../lib/statement";
import type { CaseOutcome, StatementKind } from "../types";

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
 * Takes back `stated` and nothing newer: the case is read first, because the withdraw route takes
 * no identity. Outside React on purpose, so Undo works after the case screen closed.
 */
async function withdrawStatement(
  client: QueryClient,
  caseId: string,
  stated: CaseOutcome,
  locale: Locale
): Promise<boolean> {
  try {
    const standing = operatorStatement(await fetchCase(caseId, undefined));
    if (!standing || !sameStatement(standing, stated)) {
      await readAgain(client);
      const nothing = standing ? m.cases_result_newer : m.cases_result_none;
      toast.info(nothing({}, { locale }));
      return false;
    }
    const { withdrawn } = await withdrawCaseOutcome(caseId);
    await readAgain(client);
    const done = withdrawn ? m.cases_result_withdrawn : m.cases_result_none;
    toast.success(done({}, { locale }));
    return true;
  } catch (error) {
    const fallback = m.cases_result_withdraw_failed({}, { locale });
    toast.error(refusalText(error, fallback, locale));
    return false;
  }
}

export function useStateResult(caseId: string) {
  const locale = useLocale();
  const client = useQueryClient();
  // One key for each intention: a retry keeps it, other content gets a new one.
  const intention = useRef<(Statement & { sent: boolean }) | null>(null);
  const busy = useRef(false);
  const mutation = useMutation({
    mutationFn: (statement: Statement) => stateCaseOutcome(caseId, statement),
    onSuccess: () => readAgain(client),
    retry: false,
  });

  /** Resolves to true when the statement stands. A second call while one runs sends nothing. */
  async function state(kind: StatementKind, note: string): Promise<boolean> {
    if (busy.current) return false;
    busy.current = true;
    const text = note.trim();
    const kept = intention.current;
    const next =
      kept && kept.kind === kind && kept.note === text
        ? kept
        : { kind, note: text, idempotency_key: createClientId(), sent: false };
    intention.current = next;
    const retried = next.sent;
    next.sent = true;
    try {
      const { created, outcome } = await mutation.mutateAsync({
        kind,
        note: text,
        idempotency_key: next.idempotency_key,
      });
      intention.current = null;
      if (!outcome || (!created && !retried)) {
        toast.info(m.cases_result_already({}, { locale }));
        return true;
      }
      toast.success(m.cases_result_saved({ result: outcomeLabel(outcome, locale) }, { locale }), {
        action: {
          label: m.cases_undo({}, { locale }),
          onClick: () => void withdrawStatement(client, caseId, outcome, locale),
        },
      });
      return true;
    } catch (error) {
      // A used key can never carry this content, so the next try needs another one.
      if (error instanceof CasesApiError && error.status === 409) intention.current = null;
      return false;
    } finally {
      busy.current = false;
    }
  }

  async function withdraw(stated: CaseOutcome): Promise<boolean> {
    if (busy.current) return false;
    busy.current = true;
    try {
      return await withdrawStatement(client, caseId, stated, locale);
    } finally {
      busy.current = false;
    }
  }

  const error = mutation.isError
    ? refusalText(mutation.error, m.cases_result_failed({}, { locale }), locale)
    : null;

  return { state, withdraw, saving: mutation.isPending, error, clearError: mutation.reset };
}
