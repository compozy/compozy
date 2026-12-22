import {
  createContext,
  use,
  useEffect,
  useLayoutEffect,
  useMemo,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import {
  AppState,
  Keyboard,
  Modal,
  Platform,
  StyleSheet,
  View,
  type ModalProps,
} from "react-native";
import { FullWindowOverlay } from "react-native-screens";

import { useDataSource } from "@/data/data-source-context";

import { AppLockScreen } from "./app-lock-screen";
import { AppLock } from "./app-lock-service";
import { PrivacyCover } from "./privacy-cover";

interface AppLockContextValue {
  enabled: boolean;
  /** False when the phone has no biometrics and no passcode, so nothing can lock the app. */
  available: boolean;
  /** False while the lock screen or the cover hides the session. A link opens its screen after it. */
  contentVisible: boolean;
  /** Turns app lock on or off. Off needs a biometric or passcode check. */
  setEnabled(next: boolean): Promise<void>;
  /** For decisions (S6): true when a new check must run before sending. */
  needsRecheck(): boolean;
  /** Records a passed check, so decisions within 1 minute skip the prompt. */
  recordCheck(): void;
  /**
   * Runs the check for a decision when one is due, and records it. `always` asks every time
   * (account deletion). True means that the user may continue.
   */
  confirm(reason: string, options?: { always?: boolean }): Promise<boolean>;
}

const AppLockContext = createContext<AppLockContextValue | null>(null);

export interface AppLockProviderProps {
  /** The lock applies only to a signed-in account. */
  active: boolean;
  /**
   * True for a session restored at launch: the app starts locked after 5 minutes away. False right
   * after a sign-in: the user just proved who they are.
   */
  startLocked?: boolean;
  children: ReactNode;
}

/** App lock (US-008): draws the lock screen and hides the app switcher snapshot. */
export function AppLockProvider({ active, startLocked = true, children }: AppLockProviderProps) {
  const { appLock, biometrics } = useDataSource();
  const lock = useMemo(() => new AppLock({ ...appLock, biometrics }), [appLock, biometrics]);
  const state = useSyncExternalStore(lock.subscribe, lock.getSnapshot);

  // A layout effect, so the lock decides before the first frame of the session shows.
  useLayoutEffect(() => {
    if (active) {
      lock.start({ restored: startLocked, background: AppState.currentState === "background" });
    } else lock.stop();
  }, [active, startLocked, lock]);

  useEffect(() => {
    const subscription = AppState.addEventListener("change", lock.handleAppState);
    return () => subscription.remove();
  }, [lock]);

  // Until the lock starts, the session shows nothing. After sign-out, nothing needs a cover.
  const overlay = !active ? "none" : state.active ? state.overlay : "cover";

  // The system check opens with the lock screen, so a normal unlock needs no tap.
  useEffect(() => {
    if (overlay !== "lock") return;
    Keyboard.dismiss();
    if (AppState.currentState !== "background") {
      void lock.unlock();
      return;
    }
    // A push can start the app in the background, where the system shows no check.
    const subscription = AppState.addEventListener("change", next => {
      if (next !== "active") return;
      subscription.remove();
      void lock.unlock();
    });
    return () => subscription.remove();
  }, [overlay, lock]);

  const { enabled, available } = state;
  const contentVisible = active && overlay === "none";
  const value = useMemo<AppLockContextValue>(
    () => ({
      enabled,
      available,
      contentVisible,
      setEnabled: next => lock.setEnabled(next),
      needsRecheck: () => lock.needsRecheck(),
      recordCheck: () => lock.recordCheck(),
      confirm: (reason, options) => lock.confirm(reason, options),
    }),
    [enabled, available, contentVisible, lock]
  );

  return (
    <AppLockContext value={value}>
      {children}
      {overlay !== "none" && (
        <Overlay>
          {overlay === "lock" ? (
            <AppLockScreen
              state={state.screen}
              checking={state.checking}
              onUnlock={() => void lock.unlock()}
            />
          ) : (
            <PrivacyCover />
          )}
        </Overlay>
      )}
    </AppLockContext>
  );
}

/**
 * Draws above everything. On iOS, native sheets sit above the React root view, so the
 * overlay needs its own window. On Android, sheets are part of the same view tree, and a modal needs
 * `ContentModal`.
 */
function Overlay({ children }: { children: ReactNode }) {
  const content = <View style={StyleSheet.absoluteFill}>{children}</View>;
  if (Platform.OS !== "ios") return content;
  return (
    <FullWindowOverlay unstable_accessibilityContainerViewIsModal>{content}</FullWindowOverlay>
  );
}

/**
 * A modal with session content. On Android a modal is a window above the app and above the overlay,
 * so it hides while the lock screen or the cover shows. On iOS the overlay covers it. The gallery has
 * no lock.
 */
export function ContentModal(props: Omit<ModalProps, "visible">) {
  const lock = use(AppLockContext);
  const visible = Platform.OS === "ios" || lock === null || lock.contentVisible;
  return <Modal {...props} visible={visible} />;
}

export function useAppLock(): AppLockContextValue {
  const value = use(AppLockContext);
  if (!value) throw new Error("useAppLock needs an AppLockProvider above it.");
  return value;
}
