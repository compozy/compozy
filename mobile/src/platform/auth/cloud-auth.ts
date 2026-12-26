import {
  toBridgeError,
  type NativeSessionState,
  type SessionChangeEvent,
  type SignOutResult,
} from "compozy-bridge";

import type { AuthApi } from "@/data/data-source";
import type { KeyValueStore } from "@/data/key-value-store";
import type { AccountSession, AuthProvider, SignInErrorCode } from "@/data/types";

import type { ProviderSignIn } from "./provider-sign-in";

export interface CloudAuthDeps {
  provider: Pick<ProviderSignIn, "signIn">;
  getSession(): Promise<NativeSessionState>;
  /**
   * Native sign-out: `DELETE /v1/devices/{self}` for at most 10 seconds, then keys, tokens, and
   * bridge grants.
   */
  signOut(): Promise<SignOutResult>;
  onSessionChange(listener: (event: SessionChangeEvent) => void): void;
  cloudFetch(path: string, init?: RequestInit): Promise<Response>;
  /** The encrypted store. It keeps the last account read for the next launch. */
  store: Pick<KeyValueStore, "getString" | "set">;
  /** Opens the encrypted store. It must settle before the first read of a launch. */
  openStore(): Promise<void>;
  /** Resolves when the app is in the foreground again. */
  nextForeground(): Promise<void>;
  /** Deletes the encrypted store and the caches in memory (Business Rule 35). */
  deleteLocalData(): void;
}

/** The account fields of an enrollment, of `GET /v1/account`, and of the stored copy. */
interface RawAccount {
  id?: unknown;
  email?: unknown;
  plan?: unknown;
  provider?: unknown;
}

const KEY_ACCOUNT = "session.account";

const PROVIDERS: readonly AuthProvider[] = ["apple", "google", "github"];

function toSession(deviceId: string, accountId: string, raw: RawAccount): AccountSession {
  return {
    accountId,
    deviceId,
    email: typeof raw.email === "string" ? raw.email : "",
    // The cloud is the only authority for Pro (ADR-003).
    plan: raw.plan === "pro" ? "pro" : "free",
    provider: PROVIDERS.find(provider => provider === raw.provider) ?? null,
  };
}

/** Maps a cloud or bridge error code to a sign-in error (US-001 edge cases, `_dx.md` Errors). */
export function signInErrorCode(code: string): SignInErrorCode {
  switch (code) {
    case "cloud_unreachable":
    case "network_error":
      return "offline";
    case "app_update_required":
    case "account_suspended":
    case "rate_limited":
      return code;
    default:
      return "unknown";
  }
}

/**
 * The account of this phone over the native bridge (US-001, US-002, US-007). Native code holds
 * every token. This side keeps the account data that the screens read.
 */
export function createCloudAuth(deps: CloudAuthDeps): AuthApi {
  const revokedListeners = new Set<() => void>();
  let current: AccountSession | null = null;

  function adopt(session: AccountSession): AccountSession {
    current = session;
    const { accountId: id, email, plan, provider } = session;
    deps.store.set(KEY_ACCOUNT, JSON.stringify({ id, email, plan, provider }));
    return session;
  }

  /** The account of the last cloud read. The native copy is from enrollment, so its plan is old. */
  function storedAccount(): RawAccount | null {
    try {
      return JSON.parse(deps.store.getString(KEY_ACCOUNT) ?? "null") as RawAccount | null;
    } catch {
      return null;
    }
  }

  function forget(): void {
    current = null;
    deps.deleteLocalData();
  }

  /** The local data belongs to one account, so it goes before another account opens the app. */
  async function forgetFormerAccount(): Promise<void> {
    forget();
    // The next launch reads the store with the current key, so the store takes it before a write.
    await deps.openStore();
  }

  /**
   * Before the first unlock after a restart, the credentials are unreadable. The session is then
   * unknown, not signed out, so the read waits for the user.
   */
  async function readNativeSession(): Promise<NativeSessionState | null> {
    for (;;) {
      await deps.openStore();
      try {
        return await deps.getSession();
      } catch (cause) {
        if (toBridgeError(cause).code !== "credentials_locked") return null;
      }
      await deps.nextForeground();
    }
  }

  deps.onSessionChange(({ reason }) => {
    // Native code already deleted the credentials.
    if (reason !== "revoked") return;
    forget();
    for (const listener of revokedListeners) listener();
  });

  return {
    // It makes no cloud call, so the app also opens offline (US-001.AC-4).
    async restore() {
      const native = await readNativeSession();
      // The app can stop during a sign-out. Native code then answers signed out at the next start,
      // so a start without an account finishes the cleanup before another one signs in.
      if (native && !native.signedIn) {
        forget();
        return null;
      }
      const accountId = native?.accountId ?? native?.account?.id;
      if (!native?.signedIn || !native.deviceId || !accountId) return null;
      const stored = storedAccount();
      const known = stored?.id === accountId;
      // The app can stop after an enrollment and before the cleanup of the former account.
      if (stored && !known) await forgetFormerAccount();
      const account = (known ? stored : native.account) ?? {};
      // The store keeps the owner of the local data also when the next cloud read fails.
      return adopt(toSession(native.deviceId, accountId, account));
    },

    async refresh() {
      const started = current;
      if (!started) return null;
      try {
        const response = await deps.cloudFetch("/v1/account");
        if (!response.ok) return null;
        const body = (await response.json()) as RawAccount;
        // The user signed out, or signed in again, while the call ran.
        if (current?.deviceId !== started.deviceId) return null;
        return adopt(toSession(started.deviceId, started.accountId, { ...current, ...body }));
      } catch {
        return null;
      }
    },

    async signIn(provider, events) {
      try {
        const outcome = await deps.provider.signIn(provider, {
          onFinishing: () => events?.onProviderReturned?.(),
        });
        if (outcome.type === "cancel") return { kind: "cancelled" };
        const { deviceId, account } = outcome;
        // Without a readable owner, the data can belong to another account.
        if (storedAccount()?.id !== account.id) await forgetFormerAccount();
        // The enrollment answer does not name the provider.
        return {
          kind: "signed_in",
          session: adopt(toSession(deviceId, account.id, { ...account, provider })),
        };
      } catch (cause) {
        return { kind: "error", error: signInErrorCode(toBridgeError(cause).code) };
      }
    },

    async signOut() {
      let revoked = false;
      try {
        revoked = (await deps.signOut()).revoked;
      } catch {
        // The cloud can still list the phone. The local cleanup below runs in every case.
      }
      forget();
      return { revoked };
    },

    onRevoked(listener) {
      revokedListeners.add(listener);
      return () => revokedListeners.delete(listener);
    },
  };
}
