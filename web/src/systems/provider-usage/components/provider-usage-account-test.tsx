import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { CircleCheck, TriangleAlert } from "@compozy/ui/icons";

import { Button, Icon, Spinner } from "@compozy/ui";

import { useProviderAccountTest } from "../hooks/use-provider-account-test";
import type { ProviderAccountTest } from "../hooks/use-provider-proxy";
import type { ProviderProxyRecheckReason, ProviderUsagePoolAccount } from "../types";

function unavailableText(reason: ProviderProxyRecheckReason, locale: Locale): string {
  switch (reason) {
    case "management_key_missing":
      return m.web_core_usage_test_needs_key({}, { locale });
    case "management_key_refused":
      return m.web_core_usage_test_key_refused({}, { locale });
    case "verify_endpoint_unavailable":
      return m.web_core_usage_test_unavailable({}, { locale });
  }
}

/**
 * **Test now** for an account that waits for quota, with the result in place. An account that is
 * off or needs sign-in has no test. The result stays while the account can work again, and goes when
 * the account reaches its limit again.
 */
export function ProviderUsageAccountTest({
  account,
  name,
  test,
}: {
  account: Pick<ProviderUsagePoolAccount, "id" | "state">;
  /** The row's name on screen, so hidden names stay hidden here too. */
  name: string;
  test: ProviderAccountTest;
}) {
  const locale = useLocale();
  const { run, pending, passed, refusal } = useProviderAccountTest(account, test.run);
  const waiting = account.state === "waiting";
  if (!waiting && !passed) return null;
  if (test.unavailable !== null && !passed) {
    return (
      <p className="text-meta text-pretty text-muted-foreground" data-slot="provider-account-test">
        {unavailableText(test.unavailable, locale)}
      </p>
    );
  }
  const result = pending
    ? m.web_core_usage_testing({}, { locale })
    : passed
      ? m.web_core_usage_test_passed({}, { locale })
      : refusal;
  return (
    <div className="flex items-center gap-3" data-slot="provider-account-test">
      <p
        className="flex min-w-0 flex-1 items-start gap-1.5 text-meta text-pretty wrap-anywhere text-fg-2"
        role="status"
      >
        {passed && !pending ? (
          <Icon as={CircleCheck} className="mt-0.5 size-3 shrink-0 text-success" />
        ) : null}
        {refusal && !pending ? (
          <Icon as={TriangleAlert} className="mt-0.5 size-3 shrink-0 text-warning" />
        ) : null}
        {result}
      </p>
      {waiting && !passed ? (
        <Button
          aria-busy={pending || undefined}
          aria-label={m.web_core_usage_test_now_name({ name }, { locale })}
          className="shrink-0 border-line-strong"
          disabled={pending}
          onClick={run}
          size="sm"
          variant="outline"
        >
          {pending ? <Spinner aria-hidden="true" className="size-3" /> : null}
          {m.web_core_usage_test_now({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}
