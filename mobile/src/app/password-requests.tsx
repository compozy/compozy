import { useLocalSearchParams, useRouter } from "expo-router";

import { PASSWORD_APPROVALS_ROUTE } from "@/features/credentials/credential-routes";
import {
  useCredentialSnapshot,
  usePasswordActions,
  useSessionPasswords,
} from "@/features/credentials/credentials-context";
import { PasswordSheet } from "@/features/credentials/password-sheet";
import {
  sessionRefOf,
  type SessionRouteParams,
} from "@/features/sessions/list/session-sheet-routes";

/** The password requests of the open session, over its screen. */
export default function PasswordRequestsRoute() {
  const router = useRouter();
  const session = sessionRefOf(useLocalSearchParams<SessionRouteParams>());
  const requests = useSessionPasswords(session);
  const { phones } = useCredentialSnapshot();
  const { approve, deny, revoke } = usePasswordActions();
  return (
    <PasswordSheet
      requests={requests}
      phone={phones.get(session.computerId)}
      onApprove={(entry, scope) => void approve(entry, scope)}
      onDeny={entry => void deny(entry)}
      onRevoke={revoke}
      // The session covers the tabs. Without a dismissal, a second copy of the tabs opens above it.
      onSetUp={() => router.dismissTo(PASSWORD_APPROVALS_ROUTE, { withAnchor: true })}
    />
  );
}
