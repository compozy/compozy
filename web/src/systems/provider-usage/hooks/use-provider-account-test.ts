"use client";

import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { useMutation } from "@tanstack/react-query";

import { ProviderUsageApiError } from "../adapters/provider-usage-error";
import { providerUsageReason } from "../lib/error-reason";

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

/** One test of an account. The result lives as long as the open row that asked for it. */
export function useProviderAccountTest(
  accountId: string,
  test: ProviderAccountTest["run"]
): ProviderAccountTestState {
  const locale = useLocale();
  const { mutate, isPending, isSuccess, error } = useMutation({
    mutationFn: () => test(accountId),
  });
  return {
    run: () => mutate(),
    pending: isPending,
    passed: isSuccess,
    refusal: error && refusalText(error, locale),
  };
}
