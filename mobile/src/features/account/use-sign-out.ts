import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_account";
import { useCallback, useState } from "react";
import { Alert } from "react-native";

import { useSession } from "@/features/auth/session-context";

/** Asks for confirmation in a native alert, then signs this phone out (US-007.AC-1). */
export function useSignOut() {
  const { signOut } = useSession();
  const [signingOut, setSigningOut] = useState(false);

  const run = useCallback(async () => {
    setSigningOut(true);
    try {
      await signOut();
    } finally {
      setSigningOut(false);
    }
  }, [signOut]);

  const confirmSignOut = useCallback(() => {
    const options = { locale: getLocale() };
    Alert.alert(
      m.mobile_account_sign_out_title({}, options),
      m.mobile_account_sign_out_text({}, options),
      [
        { text: m.mobile_account_cancel({}, options), style: "cancel" },
        {
          text: m.mobile_account_sign_out({}, options),
          style: "destructive",
          onPress: () => void run(),
        },
      ]
    );
  }, [run]);

  return { signingOut, confirmSignOut };
}
