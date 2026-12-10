import { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import {
  accountKeys,
  cancelAccountLogin,
  noticeFromSignInError,
  openAccountSignInStream,
} from "@/systems/account";

import { linkRemoteHost } from "../adapters/remote-host-api";
import { computerRegistryKeys } from "../lib/query-keys";

interface RemoteLinkActivationDetails {
  attemptId: string;
  url: string;
  code: string;
  expiresAt: number;
}

function waitForLinkSignIn(activation: RemoteLinkActivationDetails, signal: AbortSignal) {
  signal.throwIfAborted();
  return new Promise<void>((resolve, reject) => {
    const finish = (error?: Error) => {
      close();
      clearTimeout(timer);
      signal.removeEventListener("abort", abort);
      if (error) reject(error);
      else resolve();
    };
    const abort = () => finish(signal.reason);
    const timer = setTimeout(
      () => finish(new Error("Sign-in timed out. Try again.")),
      activation.expiresAt - Date.now()
    );
    const close = openAccountSignInStream({
      onProgress: ({ attempt_id, state, code }) => {
        if (attempt_id !== activation.attemptId) return;
        if (state === "signed_in") finish();
        if (state === "failed" || state === "expired" || state === "cancelled") {
          const notice = noticeFromSignInError({
            code: state === "expired" ? "account_login_expired" : code || state,
          });
          finish(new Error(notice.message));
        }
      },
    });
    signal.addEventListener("abort", abort, { once: true });
  });
}

export function useRemoteLink(
  options: { onLinked?: () => void; onError?: (error: Error) => void } = {}
) {
  const queryClient = useQueryClient();
  const active = useRef<AbortController | null>(null);
  const [activation, setActivation] = useState<RemoteLinkActivationDetails | null>(null);

  useEffect(() => () => active.current?.abort(), []);

  const link = useMutation({
    mutationFn: async ({ signal }: AbortController) => {
      let result = await linkRemoteHost({}, signal);
      if (result.attempt_id) {
        const url = result.verification_uri_complete || result.verification_uri;
        const expiresAt = Date.parse(result.expires_at ?? "");
        if (!url || !result.user_code || !Number.isFinite(expiresAt)) {
          throw new Error("Compozy Cloud returned incomplete verification details.");
        }
        const details = { attemptId: result.attempt_id, url, code: result.user_code, expiresAt };
        const signedIn = waitForLinkSignIn(details, signal);
        setActivation(details);
        await signedIn;
        setActivation(null);
        // The CLI also calls Link again to get the result of the daemon's serialized link.
        result = await linkRemoteHost({}, signal);
      }
      if (!result.computer_id || !result.enabled) {
        throw new Error("Could not turn on remote access.");
      }
    },
    onSettled: async (_data, _error, controller) => {
      setActivation(null);
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.list() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.available() });
      await queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      if (active.current === controller) active.current = null;
    },
  });

  return {
    activation,
    error: link.error?.name === "AbortError" ? null : (link.error?.message ?? null),
    pending: link.isPending,
    start: () => {
      if (active.current) return;
      const controller = new AbortController();
      active.current = controller;
      link.mutate(controller, {
        onSuccess: () => {
          if (!controller.signal.aborted) options.onLinked?.();
        },
        onError: error => {
          if (error.name !== "AbortError") options.onError?.(error);
        },
      });
    },
    cancel: async () => {
      active.current?.abort();
      if (!activation) return;
      try {
        await cancelAccountLogin(activation.attemptId);
      } catch (error) {
        options.onError?.(error instanceof Error ? error : new Error("Could not cancel sign-in."));
      }
    },
  };
}
