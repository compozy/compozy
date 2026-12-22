import { useMemo, useSyncExternalStore } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { AccountSession, AuthProvider } from "@/data/types";
import { useSession } from "@/features/auth/session-context";
import { isStoreSource } from "@/features/billing/subscription-model";
import { useAccountOverview } from "@/features/billing/use-account-overview";
import { openStoreSubscriptions, STORE_SUBSCRIPTION_URL } from "@/lib/links";

import { DeleteAccountFlow } from "./delete-account-flow";
import { DeleteAccountView } from "./delete-account-view";

/** Runs the deletion flow for the signed-in account. */
export function DeleteAccountScreen({
  session,
  provider,
}: {
  session: AccountSession;
  provider: AuthProvider;
}) {
  const { account, biometrics } = useDataSource();
  const { completeDeletion } = useSession();
  const { state: overview } = useAccountOverview();
  const flow = useMemo(
    () =>
      new DeleteAccountFlow({
        account,
        biometrics,
        email: session.email,
        provider,
        onDeleted: completeDeletion,
      }),
    [account, biometrics, completeDeletion, provider, session.email]
  );
  const state = useSyncExternalStore(flow.subscribe, flow.getSnapshot);

  const source = overview.status === "ready" ? overview.overview.subscription?.source : undefined;
  const storeSubscription = isStoreSource(source) ? source : null;
  return (
    <DeleteAccountView
      state={state}
      account={{ email: session.email, provider }}
      storeSubscription={storeSubscription}
      cancelsSubscription={source === "stripe"}
      onReauthenticate={() => void flow.reauthenticate()}
      onSubmitCode={code => void flow.submitCode(code)}
      onResendCode={() => void flow.reauthenticate()}
      onDelete={email => void flow.confirm(email)}
      onManageSubscription={() => {
        if (storeSubscription) openStoreSubscriptions(STORE_SUBSCRIPTION_URL[storeSubscription]);
      }}
    />
  );
}
