"use client";

import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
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

type TestRun = { status: "idle" | "pending" | "passed" } | { status: "refused"; error: unknown };

function refusalText(error: unknown, locale: Locale): string {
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
 *
 * The state is local, without a query client, because prototypes render the row too.
 */
export function useProviderAccountTest(
  { id, state }: Pick<ProviderUsagePoolAccount, "id" | "state">,
  test: ProviderAccountTest["run"]
): ProviderAccountTestState {
  const locale = useLocale();
  // A reading after the result showed the account in another state, so its wait is over.
  const [waitOver, setWaitOver] = useState(false);
  const [testRun, setTestRun] = useState<TestRun>({ status: "idle" });
  const passed = testRun.status === "passed";
  const refused = testRun.status === "refused";
  const waiting = state === "waiting";
  if (!waitOver && !waiting && (passed || refused)) setWaitOver(true);
  const sameWait = waiting && !waitOver;
  return {
    run: () => {
      setWaitOver(false);
      setTestRun({ status: "pending" });
      void test(id).then(
        () => setTestRun({ status: "passed" }),
        (error: unknown) => setTestRun({ status: "refused", error })
      );
    },
    pending: testRun.status === "pending",
    passed: passed && (sameWait || state === "available"),
    refusal: sameWait && testRun.status === "refused" ? refusalText(testRun.error, locale) : null,
  };
}
