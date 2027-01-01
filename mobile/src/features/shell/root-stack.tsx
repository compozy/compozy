import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { Stack } from "expo-router";

import type { SessionState } from "@/features/auth/session-context";

import { useNavigationTheme } from "./navigation-theme";
import { headerFontOptions } from "./stack-options";

const SHEET = {
  presentation: "formSheet",
  sheetAllowedDetents: "fitToContents",
  sheetGrabberVisible: true,
  // `--radius-sheet` of the phone theme.
  sheetCornerRadius: 26,
} as const;

/**
 * The first screen of each state, by route name. Undefined while the stored session loads. The
 * anchor of `(tabs)` selects the computers, because the router ignores a nested screen here.
 */
function replacementRoute(state: SessionState, appOpen: boolean) {
  if (state.status === "loading") return undefined;
  if (state.status === "signed_out") return "sign-in";
  if (!appOpen) return "paywall";
  return "(tabs)";
}

/**
 * The screens of the app and the guards that open them. `appOpen` is true while the account can
 * use the screens behind the paywall.
 */
export function RootStack({ state, appOpen }: { state: SessionState; appOpen: boolean }) {
  const locale = useLocale();
  const theme = useNavigationTheme();
  // Without a color, Expo Router makes a sheet of iOS 26 transparent, and glass shows below the content.
  const sheet = { ...SHEET, contentStyle: { backgroundColor: theme.colors.background } };
  const signedIn = state.status === "signed_in";
  const signedOut = state.status === "signed_out";
  // No session at the start of the app. A sign-out has a reason.
  const coldWelcome = signedOut && state.reason === undefined;
  // The screen that replaces a screen the user can no longer see. Without it the stack falls back
  // to `index`, which draws nothing. iOS can keep that empty screen when a sheet closes at the same
  // time, and the stack can drop the redirect of `index` when nothing renders it again. This must be
  // a route name: the router shows the screen of a name in the same render, but it opens an href
  // only after an empty screen. The guard of this screen is always open here, so the guards cannot
  // make a loop.
  const replacement = replacementRoute(state, appOpen);

  return (
    <Stack screenOptions={{ headerShown: false, ...headerFontOptions }}>
      <Stack.Screen name="index" options={{ animation: "none" }} />
      {/* The welcome screen and Settings open it, so it needs no session. */}
      <Stack.Screen name="language" options={sheet} />
      <Stack.Protected guard={signedOut} redirectTo={replacement}>
        <Stack.Screen name="sign-in" options={{ animation: coldWelcome ? "none" : "fade" }} />
      </Stack.Protected>
      <Stack.Protected guard={signedIn && !appOpen} redirectTo={replacement}>
        <Stack.Screen name="paywall" options={{ animation: "fade" }} />
      </Stack.Protected>
      <Stack.Protected guard={appOpen} redirectTo={replacement}>
        <Stack.Screen name="(tabs)" options={{ animation: "fade" }} />
        <Stack.Screen name="allow-notifications" options={sheet} />
        {/* The screen draws its own bar, with the face and the state of the session. */}
        <Stack.Screen name="session" />
        <Stack.Screen name="session-details" options={sheet} />
        <Stack.Screen
          name="session-changes"
          options={{
            headerShown: true,
            title: m.mobile_shell_changes({}, { locale }),
            headerBackTitle: m.mobile_shell_session({}, { locale }),
          }}
        />
        {/* The screen names the agent when its session loads. */}
        <Stack.Screen
          name="session-messages"
          options={{
            headerShown: true,
            title: "",
            headerBackTitle: m.mobile_shell_session({}, { locale }),
          }}
        />
        <Stack.Screen name="new-session" options={sheet} />
        <Stack.Screen name="session-runtime" options={sheet} />
        <Stack.Screen name="session-actions" options={sheet} />
        <Stack.Screen name="session-rename" options={sheet} />
        <Stack.Screen name="session-later" options={sheet} />
        <Stack.Screen name="session-labels" options={sheet} />
        <Stack.Screen name="password-requests" options={sheet} />
      </Stack.Protected>
      <Stack.Protected guard={signedIn} redirectTo={replacement}>
        <Stack.Screen name="account" options={sheet} />
        <Stack.Screen
          name="delete-account"
          options={{
            headerShown: true,
            title: m.mobile_shell_delete_account({}, { locale }),
            headerBackTitle: m.mobile_shell_back({}, { locale }),
            // The action stays below the scroll view, so the content starts below the header.
            headerTransparent: false,
            headerStyle: { backgroundColor: theme.colors.background },
            headerShadowVisible: false,
          }}
        />
      </Stack.Protected>
    </Stack>
  );
}
