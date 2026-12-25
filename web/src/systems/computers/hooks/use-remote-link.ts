import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";

import { toast } from "@compozy/ui";
import {
  accountKeys,
  cancelAccountLogin,
  continueAfterSignIn,
  fetchAccountStatus,
  noticeFromSignInError,
  openAccountSignInStream,
  sanitizeSignInRedirect,
  type AccountStatusPayload,
} from "@/systems/account";

import { fetchRemoteStatus, linkRemoteHost, RemoteHostApiError } from "../adapters/remote-host-api";
import { computerRegistryKeys } from "../lib/query-keys";
import type { RemoteLinkResponse } from "../types";

const LINK_STATUS_READ_TIMEOUT_MS = 2_000;
const LINK_CANCEL_TIMEOUT_MS = 5_000;

interface RemoteLinkActivationDetails {
  attemptId: string;
  url: string;
  code: string;
  expiresAt: number;
}

interface RemoteLinkOperation {
  controller: AbortController;
  attemptId?: string;
  cancelling?: Promise<void>;
}

function cancelLinkSignIn(operation: RemoteLinkOperation) {
  if (!operation.attemptId) return Promise.resolve();
  operation.cancelling ??= cancelAccountLogin(
    operation.attemptId,
    AbortSignal.timeout(LINK_CANCEL_TIMEOUT_MS)
  )
    .then(() => {
      operation.attemptId = undefined;
      operation.controller.abort();
    })
    .finally(() => {
      operation.cancelling = undefined;
    });
  return operation.cancelling;
}

function linkActivation(
  result: RemoteLinkResponse,
  attemptId: string,
  locale: Locale = getLocale()
): RemoteLinkActivationDetails {
  const url = result.verification_uri_complete || result.verification_uri;
  const expiresAt = Date.parse(result.expires_at ?? "");
  if (!url || !result.user_code || !Number.isFinite(expiresAt)) {
    throw new Error(
      m.computers_compozy_cloud_returned_incomplete_verification_details({}, { locale })
    );
  }
  return { attemptId, url, code: result.user_code, expiresAt };
}

async function readLinkedHost(signal: AbortSignal) {
  const [account, remote] = await Promise.all([
    fetchAccountStatus(signal),
    fetchRemoteStatus(signal),
  ]);
  return account.signed_in && Boolean(remote.computer_id) && remote.enabled && !remote.diagnosis;
}

function waitForLinkSignIn(
  activation: RemoteLinkActivationDetails,
  operation: RemoteLinkOperation,
  locale: Locale = getLocale()
) {
  const { signal } = operation.controller;
  signal.throwIfAborted();
  return new Promise<"signed_in" | "linked">((resolve, reject) => {
    let settled = false;
    let statusRead: AbortController | undefined;
    let statusTimer: ReturnType<typeof setTimeout> | undefined;
    let signedIn = false;
    let expiring = false;
    const finish = (result: "signed_in" | "linked" | null, error?: unknown) => {
      if (settled) return;
      settled = true;
      close();
      clearTimeout(timer);
      clearTimeout(statusTimer);
      statusRead?.abort();
      signal.removeEventListener("abort", abort);
      if (result === null) reject(error);
      else resolve(result);
    };
    const abort = () => finish(null, signal.reason);
    const completeRead = (read: AbortController, linked: boolean) => {
      if (settled || statusRead !== read) return;
      statusRead = undefined;
      clearTimeout(statusTimer);
      read.abort();
      if (linked) finish("linked");
      else if (signedIn) finish("signed_in");
      else if (expiring)
        finish(null, new Error(m.computers_sign_in_timed_out_try_again({}, { locale })));
    };
    const reconcile = () => {
      clearTimeout(statusTimer);
      statusRead?.abort();
      const read = new AbortController();
      statusRead = read;
      statusTimer = setTimeout(() => completeRead(read, false), LINK_STATUS_READ_TIMEOUT_MS);
      void readLinkedHost(read.signal).then(
        linked => completeRead(read, linked),
        () => completeRead(read, false)
      );
    };
    const expire = () => {
      if (settled || expiring) return;
      expiring = true;
      // Give the final read its own deadline even if the reconnect read is still pending.
      reconcile();
    };
    const close = openAccountSignInStream({
      onOpen: () => {
        if (!settled && !statusRead && !expiring) reconcile();
      },
      onProgress: ({ attempt_id, state, code }) => {
        if (attempt_id !== activation.attemptId) return;
        if (state === "signed_in") {
          signedIn = true;
          if (!statusRead) finish("signed_in");
        }
        if (state === "cancelled" && operation.cancelling) return;
        if (state === "expired") expire();
        if (state === "failed" || state === "cancelled") {
          const notice = noticeFromSignInError({ code: code || state }, locale);
          finish(null, new Error(notice.message));
        }
      },
    });
    const timer = setTimeout(expire, activation.expiresAt - Date.now());
    signal.addEventListener("abort", abort, { once: true });
  });
}

function waitForRemoteStatusRefresh(refresh: Promise<void>) {
  return new Promise<void>(resolve => {
    const finish = () => {
      clearTimeout(timer);
      resolve();
    };
    const timer = setTimeout(finish, LINK_STATUS_READ_TIMEOUT_MS);
    void refresh.then(finish, finish);
  });
}

function requireEnabledLink(result: RemoteLinkResponse, locale: Locale = getLocale()) {
  if (!result.computer_id || !result.enabled) {
    throw new Error(m.computers_could_not_turn_on_remote_access({}, { locale }));
  }
}

function preserveLinkOnGateRefusal(
  queryClient: QueryClient,
  account: AccountStatusPayload | undefined,
  redirect: string | undefined,
  error: unknown,
  locale: Locale = getLocale()
) {
  if (
    !(error instanceof RemoteHostApiError) ||
    error.status !== 401 ||
    (error.code !== "sign_in_required" && error.code !== "reauth_required") ||
    account?.gate !== "enforced" ||
    !account.email ||
    !redirect
  ) {
    return;
  }

  continueAfterSignIn(queryClient, {
    redirect,
    email: account.email.toLowerCase(),
    run: async () => {
      requireEnabledLink(await linkRemoteHost(), locale);
      toast.success(m.computers_linked_this_computer_and_turned_on_remote_access({}, { locale }));
    },
  });
}

export function useRemoteLink(
  options: { onLinked?: () => void; onError?: (error: Error) => void } = {}
) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const router = useRouter({ warn: false });
  const active = useRef<RemoteLinkOperation | null>(null);
  const [activation, setActivation] = useState<RemoteLinkActivationDetails | null>(null);
  const [cancelError, setCancelError] = useState<string | null>(null);

  useEffect(() => () => active.current?.controller.abort(), []);

  const link = useMutation({
    mutationFn: async (operation: RemoteLinkOperation) => {
      const { signal } = operation.controller;
      const account = queryClient.getQueryData<AccountStatusPayload>(accountKeys.status());
      const redirect = sanitizeSignInRedirect(router?.state?.location?.href);
      try {
        signal.throwIfAborted();
        // Keep the response so an attempt that arrives after dismissal can still be cancelled.
        let result = await linkRemoteHost();
        operation.attemptId = result.attempt_id;
        signal.throwIfAborted();
        if (operation.attemptId) {
          const details = linkActivation(result, operation.attemptId, locale);
          const signedIn = waitForLinkSignIn(details, operation, locale);
          setActivation(details);
          const completion = await signedIn;
          operation.attemptId = undefined;
          setActivation(null);
          if (completion === "linked") return;
          result = await linkRemoteHost({}, signal);
          operation.attemptId = result.attempt_id;
        }
        requireEnabledLink(result, locale);
      } catch (error) {
        if (!signal.aborted || router?.state?.location?.pathname === "/sign-in") {
          preserveLinkOnGateRefusal(queryClient, account, redirect, error, locale);
        }
        throw error;
      } finally {
        if (operation.attemptId) {
          try {
            await cancelLinkSignIn(operation);
          } catch {
            toast.error(m.computers_could_not_cancel_sign_in_the_verification_code({}, { locale }));
          }
        }
      }
    },
    onSettled: async (_data, error, operation) => {
      setActivation(null);
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.list() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.available() });
      const refresh = queryClient.invalidateQueries({
        queryKey: computerRegistryKeys.remoteStatus(),
      });
      if (!error) await waitForRemoteStatusRefresh(refresh);
      if (active.current === operation) active.current = null;
    },
  });

  return {
    activation,
    error:
      cancelError ?? (link.error?.name === "AbortError" ? null : (link.error?.message ?? null)),
    pending: link.isPending,
    start: () => {
      if (active.current) return;
      setCancelError(null);
      const operation = { controller: new AbortController() };
      active.current = operation;
      link.mutate(operation, {
        onSuccess: () => {
          if (!operation.controller.signal.aborted) options.onLinked?.();
        },
        onError: error => {
          if (error.name !== "AbortError") options.onError?.(error);
        },
      });
    },
    cancel: async () => {
      const operation = active.current;
      if (!operation) return true;
      if (!operation.attemptId) {
        operation.controller.abort();
        return true;
      }
      try {
        await cancelLinkSignIn(operation);
        setCancelError(null);
        return true;
      } catch {
        const message = m.computers_could_not_cancel_sign_in_try_again({}, { locale });
        setCancelError(message);
        options.onError?.(new Error(message));
        return false;
      }
    },
  };
}
