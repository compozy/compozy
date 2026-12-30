import type { AccountApi } from "./account";
import type { BillingApi, StoreApi } from "./billing";
import type { CredentialsApi } from "./credentials";
import type { KeyValueStore } from "./key-value-store";
import type { NeedsYouApi } from "./needs-you";
import type { NotificationsApi } from "./notifications";
import type { ReminderSettingsApi } from "./reminder-settings";
import type { SessionsApi } from "./sessions";
import type {
  AccountSession,
  AuthProvider,
  BiometricCapability,
  BiometricResult,
  ComputerSnapshot,
  SignInOutcome,
} from "./types";

export interface AuthApi {
  /**
   * Reads the stored session at launch. Null when signed out. The answer waits while the phone
   * cannot read its credentials (before the first unlock after a restart).
   */
  restore(): Promise<AccountSession | null>;
  /** Reads the account again (plan, email). Null when the cloud does not answer: keep the last one. */
  refresh(): Promise<AccountSession | null>;
  /**
   * Opens the provider sheet and finishes enrollment. `onProviderReturned` fires
   * when the sheet closes with a result and enrollment starts ("Signing in…").
   */
  signIn(provider: AuthProvider, events?: { onProviderReturned?(): void }): Promise<SignInOutcome>;
  /**
   * Signs this phone out (Business Rule 1): revokes this device first, then deletes the keys,
   * tokens, bridge grants, and cache, whatever the revoke result is. It never rejects.
   */
  signOut(): Promise<SignOutResult>;
  /** Another device revoked this phone (US-007.AC-2). Its local data is already deleted. */
  onRevoked(listener: () => void): () => void;
}

export interface SignOutResult {
  /** False when `DELETE /v1/devices/{self}` failed, so the cloud can still list this phone. */
  revoked: boolean;
}

export interface ComputersApi {
  /** True when this phone must update its app. Changes arrive through onChange. */
  appUpdateRequired?(): boolean;
  /**
   * Reads the linked computers and starts the connections that are missing. It does not wait for
   * them: `onChange` reports each result. `reconnect` also tries the refused computers again.
   */
  list(options?: { reconnect?: boolean }): Promise<ComputerSnapshot[]>;
  /** Tries the connection to one computer again. Resolves when the attempt ends. */
  retry(computerId: string): Promise<void>;
  /** Reports the whole list when a connection changes between two `list` calls. */
  onChange(listener: (snapshots: ComputerSnapshot[]) => void): () => void;
}

/** What the app lock needs from the phone. `features/lock` owns the rules. */
export interface AppLockApi {
  /** Keeps the setting and the lock times across launches. */
  store: KeyValueStore;
  /** Current time in ms. An E2E build can move it forward. */
  now(): number;
  /** Android: keeps the app out of screenshots and of the app switcher (FLAG_SECURE). */
  setSecureRecents(enabled: boolean): void;
}

export interface BiometricsApi {
  capability(): Promise<BiometricCapability>;
  /**
   * Runs the system check. `allowPasscode` lets the system offer the device
   * passcode (no biometrics enrolled, or after failed attempts).
   */
  authenticate(reason: string, options?: { allowPasscode?: boolean }): Promise<BiometricResult>;
}

/**
 * Everything screens read or do, one interface for each area. `platform/native-data-source.ts`
 * implements it over the native bridge, and `fixture-data-source.ts` without one.
 */
export interface CompozyDataSource {
  auth: AuthApi;
  account: AccountApi;
  billing: BillingApi;
  store: StoreApi;
  appLock: AppLockApi;
  computers: ComputersApi;
  needsYou: NeedsYouApi;
  credentials: CredentialsApi;
  sessions: SessionsApi;
  biometrics: BiometricsApi;
  notifications: NotificationsApi;
  reminders: ReminderSettingsApi;
  /**
   * Choices of this phone that stay after a sign-out, such as the theme. The store is not
   * encrypted, so it never holds account or session data.
   */
  preferences: KeyValueStore;
  /** Small values of the screens: drafts and last choices. Sign-out deletes them. */
  storage: KeyValueStore;
}
