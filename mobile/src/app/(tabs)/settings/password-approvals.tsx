import { useState } from "react";

import { PasswordApprovalsView } from "@/features/credentials/password-approvals-view";
import { useActiveAccess } from "@/features/credentials/use-active-access";
import { usePasswordApprovals } from "@/features/credentials/use-password-approvals";
import { useWaitingDeviceCards } from "@/features/credentials/use-queue-cards";

export default function PasswordApprovalsRoute() {
  const { access, load: loadAccess, revoke } = useActiveAccess();
  const { computers, load, setUp, turnOff } = usePasswordApprovals(loadAccess);
  const devices = useWaitingDeviceCards();
  const [refreshing, setRefreshing] = useState(false);
  const refresh = async () => {
    setRefreshing(true);
    await load().finally(() => setRefreshing(false));
  };
  return (
    <PasswordApprovalsView
      computers={computers}
      access={access}
      devices={devices}
      refreshing={refreshing}
      onRefresh={() => void refresh()}
      onSetUp={computer => void setUp(computer)}
      onTurnOff={turnOff}
      onRevoke={entry => void revoke(entry)}
    />
  );
}
