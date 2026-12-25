import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/account";
import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";

import { toast } from "@compozy/ui";

import { evictAccountScopedState, onAccountScopeEvicted } from "@/lib/computer-scope";
import type { CreatedAccountTokenFixture } from "@/systems/computers/mocks/remote-computers-fixtures-lane-a";
import type { AccountTokenFixture } from "@/systems/computers/mocks/remote-computers-types";

import {
  AccountApiError,
  createAccountToken,
  deleteAccount,
  dismissAccountSignInNotices,
  fetchAccountStatus,
  patchAccountEmail,
  revokeAccountToken,
  type AccountStatusPayload,
} from "../adapters/account-api";
import { buildSignedOutAccountStatus, toAccountTokenView } from "../lib/account-view";
import { accountKeys } from "../lib/query-keys";
import { accountTokensOptions } from "../lib/query-options";

export interface UseAccountLifecycleMutationsInput {
  isSession: boolean;
  email: string;
  gate: string | undefined;
}

export function useAccountLifecycleMutations({
  isSession,
  email,
  gate,
}: UseAccountLifecycleMutationsInput) {
  const queryClient = useQueryClient();
  const router = useRouter();
  const locale = useLocale();
  const tokensQuery = useQuery(accountTokensOptions(isSession));

  const [createTokenOpen, setCreateTokenOpen] = useState(false);
  const [createTokenError, setCreateTokenError] = useState<string | null>(null);
  const [createdToken, setCreatedToken] = useState<CreatedAccountTokenFixture | null>(null);
  const [revokingTokenId, setRevokingTokenId] = useState<string | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  useEffect(
    () =>
      onAccountScopeEvicted(() => {
        setCreateTokenOpen(false);
        setCreateTokenError(null);
        setCreatedToken(null);
        setRevokingTokenId(null);
        setDeleteOpen(false);
        setDeleteError(null);
      }),
    []
  );

  const tokens = useMemo<AccountTokenFixture[]>(
    () => (tokensQuery.data?.tokens ?? []).map(token => toAccountTokenView(token, locale)),
    [tokensQuery.data?.tokens, locale]
  );

  const emailMutation = useMutation({
    mutationFn: (marketingOptIn: boolean) =>
      patchAccountEmail({ marketing_opt_in: marketingOptIn, source: "settings" }),
    onSuccess: updated => {
      queryClient.setQueryData(accountKeys.status(), updated);
      toast.success(
        updated.marketing_opt_in
          ? m.account_subscribed_to_product_news_and_offers({}, { locale })
          : m.account_unsubscribed_from_product_news_and_offers({}, { locale })
      );
    },
    onError: err => {
      toast.error(
        err instanceof Error
          ? err.message
          : m.account_failed_to_update_email_preference_9({}, { locale })
      );
    },
  });

  const createTokenMutation = useMutation({
    mutationFn: (name: string) => createAccountToken(name),
    onSuccess: created => {
      setCreateTokenOpen(false);
      setCreateTokenError(null);
      setCreatedToken({ id: created.id, name: created.name, token: created.token });
      void queryClient.invalidateQueries({ queryKey: accountKeys.tokens() });
    },
    onError: err => {
      setCreateTokenError(
        err instanceof Error
          ? err.message
          : m.account_failed_to_create_account_token_9({}, { locale })
      );
    },
  });

  const revokeTokenMutation = useMutation({
    mutationFn: (token: AccountTokenFixture) => revokeAccountToken(token.id),
    onMutate: token => setRevokingTokenId(token.id),
    onSettled: () => setRevokingTokenId(null),
    onSuccess: (_data, token) => {
      void queryClient.invalidateQueries({ queryKey: accountKeys.tokens() });
      toast.success(m.account_revoked_account_token_name({ name: token.name }, { locale }));
    },
    onError: err => {
      toast.error(
        err instanceof Error
          ? err.message
          : m.account_failed_to_revoke_account_token({}, { locale })
      );
    },
  });

  const dismissNoticesMutation = useMutation({
    mutationFn: () => dismissAccountSignInNotices(),
    onSuccess: () => {
      queryClient.setQueryData<AccountStatusPayload | undefined>(accountKeys.status(), current =>
        current ? { ...current, recent_sign_ins: [] } : current
      );
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
    },
    onError: err => {
      toast.error(
        err instanceof Error
          ? err.message
          : m.account_failed_to_dismiss_sign_in_notices_9({}, { locale })
      );
    },
  });

  const deleteAccountMutation = useMutation({
    mutationFn: () => deleteAccount(email),
    onSuccess: () => {
      const signedOutStatus = buildSignedOutAccountStatus(
        queryClient.getQueryData<AccountStatusPayload>(accountKeys.status()),
        "account_deleted"
      );
      setDeleteOpen(false);
      setDeleteError(null);
      setCreatedToken(null);
      evictAccountScopedState(queryClient, signedOutStatus ? { seedStatus: signedOutStatus } : {});
      if (gate && gate !== "off") {
        void router.navigate({ to: "/sign-in", replace: true });
      }
    },
    onError: err => {
      if (err instanceof AccountApiError && err.code === "confirm_email_mismatch") {
        setDeleteError(m.account_that_email_doesnt_match_this_account({}, { locale }));
        return;
      }
      if (err instanceof AccountApiError && err.code === "account_deleting") {
        setDeleteError(m.account_your_account_is_being_deleted_try_again_in({}, { locale }));
        return;
      }
      setDeleteError(
        err instanceof Error ? err.message : m.account_failed_to_delete_account_9({}, { locale })
      );
    },
  });

  return {
    tokens,
    isUpdatingEmail: emailMutation.isPending,
    createTokenOpen,
    setCreateTokenOpen: (open: boolean) => {
      setCreateTokenOpen(open);
      if (!open) setCreateTokenError(null);
    },
    createTokenError,
    isCreatingToken: createTokenMutation.isPending,
    createdToken,
    setCreatedToken,
    revokingTokenId,
    isDismissingNotices: dismissNoticesMutation.isPending,
    deleteOpen,
    setDeleteOpen: (open: boolean) => {
      setDeleteOpen(open);
      if (open) {
        void fetchAccountStatus(undefined, { refresh: true })
          .then(fresh => {
            queryClient.setQueryData(accountKeys.status(), fresh);
          })
          .catch(() => undefined);
      } else {
        setDeleteError(null);
      }
    },
    deleteError,
    isDeletingAccount: deleteAccountMutation.isPending,
    handleToggleMarketingOptIn: (next: boolean) => emailMutation.mutate(next),
    handleCreateToken: (name: string) => createTokenMutation.mutate(name),
    handleRevokeToken: (token: AccountTokenFixture) => revokeTokenMutation.mutate(token),
    handleDismissSignInNotices: () => dismissNoticesMutation.mutate(),
    handleConfirmDeleteAccount: () => deleteAccountMutation.mutate(),
  };
}
