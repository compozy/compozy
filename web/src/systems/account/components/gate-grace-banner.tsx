import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";
import { LogIn, RefreshCw, ShieldAlert } from "@compozy/ui/icons";

import { ActionResultBanner, Button, Empty } from "@compozy/ui";

import { isHostedOriginCandidate } from "@/lib/hosted-browser-auth";

import { fetchAccountStatus, type AccountGracePayload } from "../adapters/account-api";
import { formatGraceUntil } from "../lib/account-view";
import { accountKeys } from "../lib/query-keys";
import { accountStatusOptions } from "../lib/query-options";
import { isAccountGraceActive, sanitizeSignInRedirect } from "../lib/sign-in-gate";

export interface GateGraceBannerViewProps {
  grace: AccountGracePayload;
  isRetrying?: boolean;
  onSignIn?: () => void;
  onTryAgain?: () => void;
}

/**
 * Persistent, non-dismissible grace banner rendered at the top of the app shell
 * while `gate === "grace"` (`_uiux.md` U0, Rule 29, US-033).
 */
export function GateGraceBannerView({
  grace,
  isRetrying = false,
  onSignIn,
  onTryAgain,
}: GateGraceBannerViewProps) {
  const locale = useLocale();

  const untilLabel = formatGraceUntil(grace.until, locale);
  const isOffline = grace.source === "offline";
  const customMessage = grace.message?.trim();

  const message = isOffline
    ? m.account_cant_reach_compozyos_to_sign_in_compozyos_keeps(
        { until_label: untilLabel },
        { locale }
      )
    : customMessage ||
      m.account_sign_in_is_having_problems_compozyos_keeps_working(
        { until_label: untilLabel },
        { locale }
      );

  return (
    <div
      className="border-b border-line bg-canvas px-3 py-2"
      data-grace-source={grace.source}
      data-slot="gate-grace-banner"
      data-testid="gate-grace-banner"
    >
      <ActionResultBanner
        actions={
          isOffline ? (
            <Button
              disabled={isRetrying}
              onClick={onTryAgain}
              size="sm"
              type="button"
              variant="neutral"
            >
              <RefreshCw
                aria-hidden="true"
                className={isRetrying ? "app-motion-safe:animate-spin" : undefined}
              />
              {m.account_try_again({}, { locale })}
            </Button>
          ) : (
            <Button onClick={onSignIn} size="sm" type="button" variant="neutral">
              <LogIn aria-hidden="true" />
              {m.account_sign_in({}, { locale })}
            </Button>
          )
        }
        title={message}
        tone="warning"
      />
    </div>
  );
}

/** Connected grace banner mounted inside `DesktopShell`. */
export function GateGraceBanner() {
  const hosted = isHostedOriginCandidate();
  const queryClient = useQueryClient();
  const router = useRouter();
  const [isRetrying, setIsRetrying] = useState(false);
  const statusQuery = useQuery(accountStatusOptions(!hosted));

  if (hosted || !isAccountGraceActive(statusQuery.data) || !statusQuery.data?.grace) {
    return null;
  }

  const handleSignIn = () => {
    if (typeof router.navigate !== "function") return;
    const redirectTarget = sanitizeSignInRedirect(router.state?.location?.href);
    void router.navigate({
      to: "/sign-in",
      search: redirectTarget ? { redirect: redirectTarget } : {},
    });
  };

  const handleTryAgain = () => {
    if (isRetrying) return;
    setIsRetrying(true);
    void fetchAccountStatus(undefined, { refresh: true })
      .then(next => {
        queryClient.setQueryData(accountKeys.status(), next);
      })
      .catch(() => {
        void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      })
      .finally(() => setIsRetrying(false));
  };

  return (
    <GateGraceBannerView
      grace={statusQuery.data.grace}
      isRetrying={isRetrying}
      onSignIn={handleSignIn}
      onTryAgain={handleTryAgain}
    />
  );
}

export interface AccountGraceSignInPromptProps {
  onSignIn: () => void;
  testId?: string;
}

/**
 * Shown in account-dependent Settings surfaces (Computers, Account) while a
 * sign-in grace window applies (`_uiux.md` U0/U3, US-033 AC-3).
 */
export function AccountGraceSignInPrompt({
  onSignIn,
  testId = "account-grace-sign-in-prompt",
}: AccountGraceSignInPromptProps) {
  const locale = useLocale();

  return (
    <div data-testid={testId}>
      <Empty
        action={
          <Button onClick={onSignIn} size="sm" type="button">
            <LogIn aria-hidden="true" />
            {m.account_sign_in({}, { locale })}
          </Button>
        }
        description={m.account_sign_in_to_compozyos_to_manage_computers_remote({}, { locale })}
        fill={false}
        icon={ShieldAlert}
        title={m.account_sign_in_to_use_this({}, { locale })}
      />
    </div>
  );
}
