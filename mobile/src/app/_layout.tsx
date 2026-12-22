import "../../global.css";

import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { Stack, ThemeProvider } from "expo-router";
import * as SplashScreen from "expo-splash-screen";
import { StatusBar } from "expo-status-bar";
import { useEffect } from "react";
import { GestureHandlerRootView } from "react-native-gesture-handler";
import { KeyboardProvider } from "react-native-keyboard-controller";
import { SafeAreaProvider } from "react-native-safe-area-context";

import { createAppDataSource } from "@/data/app-data-source";
import { DataSourceProvider } from "@/data/data-source-context";
import { SessionProvider, useSession } from "@/features/auth/session-context";
import { BillingProvider, usePaywallHold } from "@/features/billing/billing-context";
import { applySavedLanguage } from "@/features/language/language-device";
import { AppLockProvider } from "@/features/lock/app-lock-provider";
import { NeedsYouProvider } from "@/features/needs-you/needs-you-context";
import { NotificationCoordinator } from "@/features/notifications/notification-coordinator";
import { applySavedAppearance } from "@/features/settings/appearance";
import { SessionNoticeHost } from "@/features/sessions/list/session-notice-bar";
import { useNavigationTheme } from "@/features/shell/navigation-theme";
import { headerFontOptions } from "@/features/shell/stack-options";
import { useAppFonts } from "@/theme/fonts";

void SplashScreen.preventAutoHideAsync();

/** The native splash waits this long for the first frame of the welcome screen. */
const WELCOME_WAIT_MS = 1500;

const dataSource = createAppDataSource();
applySavedAppearance(dataSource.preferences);
applySavedLanguage(dataSource.preferences);

const SHEET = {
  presentation: "formSheet",
  sheetAllowedDetents: "fitToContents",
  sheetGrabberVisible: true,
  // `--radius-sheet` of the phone theme.
  sheetCornerRadius: 26,
} as const;

export default function RootLayout() {
  return (
    <GestureHandlerRootView style={{ flex: 1 }}>
      <SafeAreaProvider>
        <KeyboardProvider>
          <DataSourceProvider value={dataSource}>
            <SessionProvider>
              <BillingProvider>
                <Shell />
              </BillingProvider>
            </SessionProvider>
          </DataSourceProvider>
        </KeyboardProvider>
      </SafeAreaProvider>
    </GestureHandlerRootView>
  );
}

function Shell() {
  const locale = useLocale();
  const { state } = useSession();
  const theme = useNavigationTheme();
  // Without a color, Expo Router makes a sheet of iOS 26 transparent, and glass shows below the content.
  const sheet = { ...SHEET, contentStyle: { backgroundColor: theme.colors.background } };
  const loading = state.status === "loading";
  const fontsReady = useAppFonts();
  const signedIn = state.status === "signed_in";
  // No session at the start of the app. A sign-out has a reason.
  const coldWelcome = state.status === "signed_out" && state.reason === undefined;
  // The paywall stays until the user sees the result of a purchase, also when the plan is Pro.
  const purchaseOpen = usePaywallHold();
  const appOpen = signedIn && state.session.plan === "pro" && !purchaseOpen;

  useEffect(() => {
    if (loading || !fontsReady) return;
    if (!coldWelcome) {
      SplashScreen.hide();
      return;
    }
    // The welcome screen starts with the frame of the splash, and hides it then. A link can open
    // another screen first, so the splash also goes without it.
    const timer = setTimeout(SplashScreen.hide, WELCOME_WAIT_MS);
    return () => clearTimeout(timer);
  }, [loading, fontsReady, coldWelcome]);

  return (
    <ThemeProvider value={theme}>
      <StatusBar style="auto" />
      <AppLockProvider active={signedIn} startLocked={signedIn && state.restored === true}>
        <NeedsYouProvider>
          <Stack screenOptions={{ headerShown: false, ...headerFontOptions }}>
            <Stack.Screen name="index" options={{ animation: "none" }} />
            {/* The welcome screen and Settings open it, so it needs no session. */}
            <Stack.Screen name="language" options={sheet} />
            <Stack.Protected guard={state.status === "signed_out"}>
              <Stack.Screen name="sign-in" options={{ animation: coldWelcome ? "none" : "fade" }} />
            </Stack.Protected>
            <Stack.Protected guard={signedIn && !appOpen}>
              <Stack.Screen name="paywall" options={{ animation: "fade" }} />
            </Stack.Protected>
            <Stack.Protected guard={appOpen}>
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
              <Stack.Screen name="new-session" options={sheet} />
              <Stack.Screen name="session-runtime" options={sheet} />
              <Stack.Screen name="session-actions" options={sheet} />
              <Stack.Screen name="session-rename" options={sheet} />
              <Stack.Screen name="session-later" options={sheet} />
              <Stack.Screen name="session-labels" options={sheet} />
            </Stack.Protected>
            <Stack.Protected guard={signedIn}>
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
          <NotificationCoordinator />
          {appOpen && <SessionNoticeHost />}
        </NeedsYouProvider>
      </AppLockProvider>
    </ThemeProvider>
  );
}
