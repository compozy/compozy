import * as m from "@compozy/i18n/messages/mobile_account";
import { useLocale } from "@compozy/i18n/react";
import CloudOff from "lucide-react-native/icons/cloud-off";
import { useState } from "react";

import { Button, EmptyState } from "@/components/ui";
import { DeleteAccountScreen } from "@/features/account/delete-account-screen";
import { useSession } from "@/features/auth/session-context";

export default function DeleteAccountRoute() {
  const { state } = useSession();
  // The screen renders once more while it closes after the deletion.
  if (state.status !== "signed_in") return null;
  const { session } = state;
  if (!session.provider) return <ProviderUnknown />;
  return <DeleteAccountScreen session={session} provider={session.provider} />;
}

/** Without the provider, the user cannot sign in again. The next cloud read names it. */
function ProviderUnknown() {
  const locale = useLocale();
  const { refresh } = useSession();
  const [loading, setLoading] = useState(false);
  return (
    <EmptyState
      icon={CloudOff}
      title={m.mobile_account_load_failed({}, { locale })}
      description={m.mobile_account_problem_offline({}, { locale })}
      className="flex-1 bg-background"
      actions={
        <Button
          label={m.mobile_account_try_again({}, { locale })}
          variant="secondary"
          loading={loading}
          onPress={() => {
            setLoading(true);
            void refresh().finally(() => setLoading(false));
          }}
        />
      }
    />
  );
}
