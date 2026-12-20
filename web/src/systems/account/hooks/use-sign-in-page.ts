import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/account";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";

import { toast } from "@compozy/ui";

import { evictAccountScopedState } from "@/lib/computer-scope";
import { unlinkRemoteHost } from "@/systems/computers/adapters/remote-host-api";
import type {
  SignInProvider,
  SignInWaitingAttemptFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures-sign-in";

import {
  AccountApiError,
  cancelAccountLogin,
  fetchAccountStatus,
  openAccountSignInStream,
  startAccountLogin,
} from "../adapters/account-api";
import { openBillingBrowserWindow, reopenBillingUrl } from "../lib/billing-window";
import { accountKeys } from "../lib/query-keys";
import { accountStatusOptions } from "../lib/query-options";
import { hasSignInContinuation, resumeAfterSignIn } from "../lib/sign-in-continuation";
import {
  isAccountGraceActive,
  noticeFromSignInError,
  resolveSignInView,
  sanitizeSignInRedirect,
  type ResolvedSignInNotice,
} from "../lib/sign-in-gate";

function readConfirmedAccount() {
  return fetchAccountStatus(AbortSignal.timeout(5_000)).catch(() => undefined);
}

export interface UseSignInPageOptions {
  redirectTo?: string;
}

export function useSignInPage(options: UseSignInPageOptions = {}) {
  const queryClient = useQueryClient();
  const router = useRouter();
  const redirectTarget = sanitizeSignInRedirect(options.redirectTo) ?? "/";
  const locale = useLocale();

  const statusQuery = useQuery(accountStatusOptions());
  const [marketingOptIn, setMarketingOptIn] = useState(false);
  const [waiting, setWaiting] = useState<SignInWaitingAttemptFixture | null>(null);
  const [notice, setNotice] = useState<ResolvedSignInNotice | null>(null);
  const [rateLimitUntilMs, setRateLimitUntilMs] = useState<number | null>(null);
  const [nowMs, setNowMs] = useState(() => Date.now());

  const activeAttemptIdRef = useRef<string | null>(null);
  const completedRef = useRef(false);

  const rateLimitRemainingSeconds = useMemo(() => {
    if (rateLimitUntilMs === null) return 0;
    return Math.max(0, Math.ceil((rateLimitUntilMs - nowMs) / 1000));
  }, [rateLimitUntilMs, nowMs]);

  useEffect(() => {
    if (rateLimitUntilMs === null) return;
    const timer = setInterval(() => {
      const currentNow = Date.now();
      setNowMs(currentNow);
      if (currentNow >= rateLimitUntilMs) {
        setRateLimitUntilMs(null);
        setNotice(current => (current?.kind === "rate_limited" ? null : current));
      }
    }, 1000);
    return () => clearInterval(timer);
  }, [rateLimitUntilMs]);

  const finishSignIn = useCallback(async () => {
    if (completedRef.current) return;
    completedRef.current = true;
    activeAttemptIdRef.current = null;
    setWaiting(null);
    setNotice(null);
    const hasContinuation = hasSignInContinuation(queryClient, redirectTarget);
    let latest = await readConfirmedAccount();
    if (!latest && hasContinuation) latest = await readConfirmedAccount();
    // Cancel and remove all prior account- and computer-scoped caches and stores before
    // seeding only the newly confirmed status (Rule 23, AST-010).
    evictAccountScopedState(queryClient, latest ? { seedStatus: latest } : {});
    if (latest) {
      const email = latest.signed_in && latest.source === "session" ? latest.email : undefined;
      try {
        await resumeAfterSignIn(queryClient, redirectTarget, email);
      } catch (error) {
        toast.error(
          error instanceof Error
            ? error.message
            : m.account_could_not_resume_the_action({}, { locale })
        );
      }
    } else if (hasContinuation) {
      toast.error(m.account_could_not_confirm_your_account_to_link_this({}, { locale }), {
        action: {
          label: m.account_open_computers({}, { locale }),
          onClick: () => void router.navigate({ to: "/settings/computers" }),
        },
      });
    }
    void router.navigate({ href: redirectTarget, replace: true });
  }, [queryClient, redirectTarget, router, locale]);

  // If the account becomes signed in (or dev build has gate off), hand over to the app immediately.
  useEffect(() => {
    const status = statusQuery.data;
    if (!status) return;
    if (status.signed_in || status.state === "signed_in" || status.gate === "off") {
      void finishSignIn();
    }
  }, [statusQuery.data, finishSignIn]);

  // Keep `/api/account/sign-in/events` subscribed while on U0 to drive waiting, errors, and completion.
  useEffect(() => {
    return openAccountSignInStream({
      onProgress: progress => {
        const currentAttempt = activeAttemptIdRef.current;
        if (progress.attempt_id && currentAttempt && progress.attempt_id !== currentAttempt) {
          return;
        }
        if (
          progress.state === "signed_in" ||
          progress.state === "done" ||
          progress.state === "succeeded"
        ) {
          void finishSignIn();
          return;
        }
        if (progress.state === "cancelled" || progress.state === "canceled") {
          activeAttemptIdRef.current = null;
          setWaiting(null);
          setNotice({
            kind: "cancelled",
            message: m.account_sign_in_was_cancelled({}, { locale: getLocale() }),
          });
          return;
        }
        if (progress.state === "expired") {
          activeAttemptIdRef.current = null;
          setWaiting(null);
          setNotice({
            kind: "timed_out",
            message: m.account_sign_in_timed_out_try_again({}, { locale: getLocale() }),
          });
          return;
        }
        if (progress.state === "failed") {
          const resolved = noticeFromSignInError({ code: progress.code }, getLocale());
          // Only an attempt started on this screen has a provider to retry.
          if (resolved.kind === "cloud_unreachable" && !currentAttempt) return;
          activeAttemptIdRef.current = null;
          setWaiting(null);
          setNotice(resolved);
        }
      },
      onState: state => {
        if (state.state === "signed_in") {
          void finishSignIn();
          return;
        }
        void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      },
    });
  }, [finishSignIn, queryClient]);

  const startLoginMutation = useMutation({
    mutationFn: async (provider: SignInProvider) => {
      const browserWindow = openBillingBrowserWindow();
      try {
        const response = await startAccountLogin({
          provider,
          marketing_opt_in: marketingOptIn,
        });
        const targetUrl = response.verification_uri_complete || response.verification_uri;
        browserWindow.navigate(targetUrl);
        return { provider, response };
      } catch (err) {
        browserWindow.close();
        throw err;
      }
    },
    onSuccess: ({ provider, response }) => {
      activeAttemptIdRef.current = response.attempt_id;
      setNotice(null);
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      setWaiting({
        attemptId: response.attempt_id,
        provider,
        userCode: response.user_code,
        verificationUri: response.verification_uri,
        verificationUriComplete: response.verification_uri_complete,
      });
    },
    onError: err => {
      activeAttemptIdRef.current = null;
      setWaiting(null);
      if (err instanceof AccountApiError) {
        if (err.code === "rate_limited" || err.status === 429) {
          const seconds = err.retryAfterSeconds ?? 60;
          const now = Date.now();
          setNowMs(now);
          setRateLimitUntilMs(now + seconds * 1000);
          setNotice(
            noticeFromSignInError({ code: "rate_limited", retryAfterSeconds: seconds }, locale)
          );
          return;
        }
        if (
          err.code === "account_cloud_unreachable" ||
          err.code === "cloud_unavailable" ||
          err.status === 503
        ) {
          setNotice(noticeFromSignInError({ code: "account_cloud_unreachable" }, locale));
          return;
        }
        setNotice(noticeFromSignInError({ code: err.code, message: err.message }, locale));
        return;
      }
      setNotice(noticeFromSignInError({ code: "account_cloud_unreachable" }, locale));
    },
  });

  const unlinkMutation = useMutation({
    mutationFn: () => unlinkRemoteHost(),
    onSuccess: () => {
      setNotice(null);
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      toast.success(m.account_unlinked_this_computer_from_remote_access({}, { locale }));
    },
    onError: err => {
      toast.error(
        err instanceof Error
          ? err.message
          : m.account_failed_to_unlink_this_computer({}, { locale })
      );
    },
  });

  const handleSelectProvider = useCallback(
    (provider: SignInProvider) => {
      if (startLoginMutation.isPending) return;
      startLoginMutation.mutate(provider);
    },
    [startLoginMutation]
  );

  const handleCancelWaiting = useCallback(() => {
    const attemptId = waiting?.attemptId ?? activeAttemptIdRef.current ?? undefined;
    activeAttemptIdRef.current = null;
    setWaiting(null);
    setNotice({ kind: "cancelled", message: m.account_sign_in_was_cancelled({}, { locale }) });
    void cancelAccountLogin(attemptId).catch(() => undefined);
  }, [waiting?.attemptId, locale]);

  const handleReopenBrowser = useCallback((attempt: SignInWaitingAttemptFixture) => {
    reopenBillingUrl(attempt.verificationUriComplete || attempt.verificationUri);
  }, []);

  const handleRetryConnection = useCallback(() => {
    const provider = startLoginMutation.variables;
    if (provider) handleSelectProvider(provider);
  }, [handleSelectProvider, startLoginMutation.variables]);

  const isGrace = isAccountGraceActive(statusQuery.data);
  const handleBackToApp = useMemo(
    () =>
      isGrace
        ? () => {
            void router.navigate({ href: redirectTarget });
          }
        : undefined,
    [isGrace, redirectTarget, router]
  );

  const view = useMemo(
    () =>
      resolveSignInView(statusQuery.data, {
        locale,
        notice,
        rateLimitRemainingSeconds,
      }),
    [statusQuery.data, notice, rateLimitRemainingSeconds, locale]
  );

  return {
    status: statusQuery.data,
    isLoading: statusQuery.isLoading,
    view,
    waiting: waiting ?? undefined,
    marketingOptIn,
    setMarketingOptIn,
    isUnlinking: unlinkMutation.isPending,
    isRetrying: notice?.kind === "cloud_unreachable" && startLoginMutation.isPending,
    handleSelectProvider,
    handleCancelWaiting,
    handleReopenBrowser,
    handleRetryConnection,
    handleUnlinkInstallation: () => unlinkMutation.mutate(),
    handleBackToApp,
  };
}
