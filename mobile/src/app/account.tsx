import { useRouter } from "expo-router";

import { AccountSheet } from "@/features/account/account-sheet";
import { useSignOut } from "@/features/account/use-sign-out";
import { useSession } from "@/features/auth/session-context";

export default function AccountRoute() {
  const router = useRouter();
  const { state } = useSession();
  const { signingOut, confirmSignOut } = useSignOut();
  // The sheet renders once more while it closes after a sign-out.
  if (state.status !== "signed_in") return null;
  return (
    <AccountSheet
      session={state.session}
      signingOut={signingOut}
      onSignOut={confirmSignOut}
      onDeleteAccount={() => {
        router.back();
        router.push("/delete-account");
      }}
    />
  );
}
