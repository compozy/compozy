"use client";

import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { useMutation } from "@tanstack/react-query";
import { useState } from "react";

import { ProviderUsageApiError } from "../adapters/provider-usage-error";
import { providerUsageReason } from "../lib/error-reason";
import type { ProviderUsagePoolAccount } from "../types";

import type { ProviderAccountTest } from "./use-provider-proxy";

export interface ProviderAccountTestState {
  run: () => void;
  pending: boolean;
  passed: boolean;
  /** Why the test did not pass; `null` without a refused test. */
  refusal: string | null;
}

function refusalText(error: Error, locale: Locale): string {
  if (error instanceof ProviderUsageApiError) {
    if (error.code)
      return providerUsageReason({ code: error.code, message: error.message }, locale);
    if (error.unreachable) return m.web_core_daemon_unavailable({}, { locale });
  }
  return m.web_core_usage_test_failed({}, { locale });
}

/**
 * One test of an account. The result is about the wait that the operator tested: it lives in the
 * open row until that wait is over, and a new wait starts without a result.
 */
export function useProviderAccountTest(
  { id, state }: Pick<ProviderUsagePoolAccount, "id" | "state">,
  test: ProviderAccountTest["run"]
): ProviderAccountTestState {
  const locale = useLocale();
  // A reading after the result showed the account in another state, so its wait is over.
  const [waitOver, setWaitOver] = useState(false);
  const { mutate, isPending, isSuccess, error } = useMutation({ mutationFn: () => test(id) });
  const waiting = state === "waiting";
  if (!waitOver && !waiting && (isSuccess || error !== null)) setWaitOver(true);
  const sameWait = waiting && !waitOver;
  return {
    run: () => {
      setWaitOver(false);
      mutate();
    },
    pending: isPending,
    passed: isSuccess && (sameWait || state === "available"),
    refusal: sameWait && error ? refusalText(error, locale) : null,
  };
}
