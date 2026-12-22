import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_auth";
import { useLocale } from "@compozy/i18n/react";
import { useIsFocused, useRouter } from "expo-router";
import * as SplashScreen from "expo-splash-screen";
import { useState } from "react";

import { deletionNotice } from "@/features/account/delete-account-screen";
import { useSession, type SignOutNotice } from "@/features/auth/session-context";
import { SignInView } from "@/features/auth/sign-in-view";
import { useSignIn } from "@/features/auth/use-sign-in";
import { useAppFonts } from "@/theme/fonts";

function noticeText(notice: SignOutNotice, locale: Locale): string {
  return notice.kind === "deleted"
    ? deletionNotice(notice.storeSubscription, locale)
    : m.mobile_auth_revoke_failed({}, { locale });
}

export default function SignInRoute() {
  const router = useRouter();
  const locale = useLocale();
  const focused = useIsFocused();
  // The native splash stays until the fonts are ready, so the entrance waits for them too.
  const fontsReady = useAppFonts();
  const session = useSession().state;
  const signedOut = session.status === "signed_out" ? session : null;
  const { state, start, retry } = useSignIn(signedOut?.reason);
  // Without a reason the app just started. A sign-out shows the final state at once.
  const [coldStart] = useState(signedOut !== null && signedOut.reason === undefined);
  if (!fontsReady) return null;
  return (
    <SignInView
      state={state}
      signOutNotice={signedOut?.notice ? noticeText(signedOut.notice, locale) : null}
      entrance={coldStart}
      paused={!focused}
      onShown={SplashScreen.hide}
      onLanguage={() => router.push("/language")}
      onProvider={provider => void start(provider)}
      onRetry={retry}
    />
  );
}
