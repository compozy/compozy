import { fixtureFreeOverview, fixtureOverviews } from "./account-fixtures";
import type { CompozyDataSource } from "./data-source";
import { expoBiometrics } from "./expo-biometrics";
import {
  createFixtureCredentials,
  credentialRequest,
  type FixtureCredentialsOptions,
} from "./fixture-credentials";
import { createFixtureNeedsYou } from "./fixture-needs-you";
import { createFixtureAccount, type FixtureAccountOptions } from "./fixture-account";
import { createFixtureNotifications } from "./fixture-notifications";
import { createFixtureReminderSettings } from "./fixture-reminder-settings";
import { createFixtureSessionsApi } from "./fixture-sessions-source";
import {
  fixtureComputers,
  fixtureFreeSession,
  fixtureSession,
  fixtureSetupSequence,
} from "./fixtures";
import { createMemoryStore } from "./key-value-store";
import type { NeedsYouComputer } from "./needs-you";
import { fixtureNeedsYouAt } from "./needs-you-fixtures";
import type { AccountSession, ComputerSnapshot, SignInOutcome } from "./types";

export interface FixtureOptions {
  /** Plan of the fixture account after sign-in. */
  plan?: "pro" | "free";
  /** What the next sign-in returns. */
  signIn?: "success" | "cancelled" | "offline" | "account_suspended" | "rate_limited";
  /** Start signed in, as after a relaunch. */
  signedIn?: boolean;
  /** Make `DELETE /v1/devices/{self}` fail during sign-out. */
  revokeFails?: boolean;
  computers?: ComputerSnapshot[];
  /** Pending requests by computer. */
  needsYou?: NeedsYouComputer[];
  /** 1Password requests and this phone as an approval device. */
  credentials?: FixtureCredentialsOptions;
  /** Each load of the computers returns the next list. The last one stays. */
  computersSequence?: ComputerSnapshot[][];
  /** Subscription, purchase, devices, and deletion. */
  account?: FixtureAccountOptions;
  /** Simulated network latency. */
  latencyMs?: number;
}

const delay = (ms: number) => new Promise<void>(resolve => setTimeout(resolve, ms));

/**
 * In-memory data source. It keeps the app usable in Expo Go and in the gallery,
 * which do not include the `compozy-bridge` module. Biometrics are real.
 */
export function createFixtureDataSource(options: FixtureOptions = {}): CompozyDataSource {
  const latency = options.latencyMs ?? 600;
  const account: AccountSession = options.plan === "free" ? fixtureFreeSession : fixtureSession;
  let session: AccountSession | null = options.signedIn ? account : null;
  let computerLoads = 0;
  const storage = createMemoryStore();

  function forgetAccount() {
    session = null;
    storage.clearAll();
  }

  const { currentPlan, ...accountApis } = createFixtureAccount(
    {
      overview: options.plan === "free" ? fixtureFreeOverview : fixtureOverviews.stripe,
      ...options.account,
    },
    {
      email: account.email,
      latencyMs: latency,
      onDeleted: forgetAccount,
    }
  );

  return {
    ...accountApis,
    auth: {
      async restore() {
        return session;
      },
      async refresh() {
        if (session) session = { ...session, plan: currentPlan() };
        return session;
      },
      async signIn(_provider, events): Promise<SignInOutcome> {
        const result = options.signIn ?? "success";
        await delay(latency);
        if (result !== "cancelled") {
          events?.onProviderReturned?.();
          await delay(latency);
        }
        if (result === "success") {
          session = account;
          return { kind: "signed_in", session: account };
        }
        if (result === "cancelled") return { kind: "cancelled" };
        if (result === "offline") return { kind: "error", error: "offline" };
        if (result === "account_suspended") return { kind: "error", error: "account_suspended" };
        return { kind: "error", error: "rate_limited" };
      },
      async signOut() {
        await delay(latency);
        forgetAccount();
        return { revoked: !options.revokeFails };
      },
      onRevoked: () => () => undefined,
    },
    appLock: {
      store: createMemoryStore(),
      now: () => Date.now(),
      setSecureRecents: () => undefined,
    },
    computers: {
      async list() {
        await delay(latency);
        const sequence = options.computersSequence;
        if (!sequence) return options.computers ?? fixtureComputers;
        const next = sequence[Math.min(computerLoads, sequence.length - 1)];
        computerLoads += 1;
        return next ?? [];
      },
      async retry() {
        await delay(latency);
      },
      onChange: () => () => undefined,
    },
    needsYou: createFixtureNeedsYou(options.needsYou ?? fixtureNeedsYouAt(Date.now()), {
      deviceId: account.deviceId,
      latencyMs: latency,
    }),
    credentials: createFixtureCredentials({
      requests: [credentialRequest("aws")],
      latencyMs: latency,
      ...options.credentials,
    }),
    sessions: createFixtureSessionsApi(latency),
    biometrics: expoBiometrics,
    notifications: createFixtureNotifications(),
    reminders: createFixtureReminderSettings(),
    preferences: createMemoryStore(),
    storage,
  };
}

const PURCHASES: Record<string, FixtureAccountOptions> = {
  cancelled: { purchase: { kind: "cancelled" } },
  pending: { purchase: { kind: "pending" } },
  failed: { purchase: { kind: "failed", reason: "unknown" } },
  not_confirmed: { confirmAfterSyncs: Number.POSITIVE_INFINITY },
};

/** Reads fixture options from `EXPO_PUBLIC_COMPOZY_FIXTURE_*` env values (README). */
export function fixtureOptionsFromEnv(): FixtureOptions {
  const plan = process.env.EXPO_PUBLIC_COMPOZY_FIXTURE_PLAN;
  const signIn = process.env.EXPO_PUBLIC_COMPOZY_FIXTURE_SIGN_IN;
  const purchase = process.env.EXPO_PUBLIC_COMPOZY_FIXTURE_PURCHASE;
  const computers = process.env.EXPO_PUBLIC_COMPOZY_FIXTURE_COMPUTERS;
  const signInValues = [
    "success",
    "cancelled",
    "offline",
    "account_suspended",
    "rate_limited",
  ] as const;
  return {
    plan: plan === "free" ? "free" : "pro",
    signIn: signInValues.find(value => value === signIn) ?? "success",
    revokeFails: process.env.EXPO_PUBLIC_COMPOZY_FIXTURE_REVOKE_FAILS === "true",
    account: purchase ? PURCHASES[purchase] : undefined,
    computersSequence: computers === "setup" ? fixtureSetupSequence : undefined,
  };
}
