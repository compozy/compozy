import "../../global.css";

import { ThemeProvider, type ErrorBoundaryProps } from "expo-router";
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
import { CredentialsProvider } from "@/features/credentials/credentials-context";
import { applySavedLanguage } from "@/features/language/language-device";
import { AppLockProvider } from "@/features/lock/app-lock-provider";
import { NeedsYouProvider } from "@/features/needs-you/needs-you-context";
import { DeliveredNotifications } from "@/features/notifications/delivered-notifications";
import { NotificationCoordinator } from "@/features/notifications/notification-coordinator";
import { applySavedAppearance } from "@/features/settings/appearance";
import { SessionNoticeHost } from "@/features/sessions/list/session-notice-bar";
import { useNavigationTheme } from "@/features/shell/navigation-theme";
import { AppUpdateNotice } from "@/features/shell/app-update-notice";
import { RootStack } from "@/features/shell/root-stack";
import { AppError, ScreenError } from "@/features/shell/screen-error";
import { useShownOnce } from "@/features/shell/use-shown-once";
import { useAppFonts } from "@/theme/fonts";

void SplashScreen.preventAutoHideAsync();

/** The native splash waits this long for the first frame of the welcome screen. */
const WELCOME_WAIT_MS = 1500;

const dataSource = createAppDataSource();
applySavedAppearance(dataSource.preferences);
applySavedLanguage(dataSource.preferences);

/** A screen that cannot draw shows this in its place. The other screens and the tabs still work. */
export const unstable_settings = { screenErrorBoundary: ScreenError };

/** An error outside the screens, in a provider or a navigator. */
export function ErrorBoundary(props: ErrorBoundaryProps) {
  return <AppError {...props} storage={dataSource.storage} />;
}

export default function RootLayout() {
  // The native splash stays until the screens come.
  if (!useShownOnce()) return null;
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
  const { state } = useSession();
  const theme = useNavigationTheme();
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
          <CredentialsProvider>
            <RootStack state={state} appOpen={appOpen} />
            {appOpen && <AppUpdateNotice />}
            <NotificationCoordinator />
            {appOpen && <DeliveredNotifications />}
            {appOpen && <SessionNoticeHost />}
          </CredentialsProvider>
        </NeedsYouProvider>
      </AppLockProvider>
    </ThemeProvider>
  );
}
