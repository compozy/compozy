import { AppState, type NativeEventSubscription } from "react-native";

import type { AccountApi, AccountOverview } from "@/data/account";
import type {
  BillingApi,
  StoreApi,
  StoreProduct,
  StorePurchaseOutcome,
  StoreRestoreOutcome,
} from "@/data/billing";

import { INITIAL_PAYWALL, type PaywallNotice, type PaywallState } from "./paywall-state";

/** Time between two `store-sync` calls while a purchase finishes. */
export const FINISHING_POLL_MS = 3_000;
/** After this time the finishing view says how long it can take (US-003.EC-3). */
export const FINISHING_SLOW_MS = 10_000;
/** After this time the app stops the automatic checks (US-003.EC-3). */
export const FINISHING_TIMEOUT_MS = 120_000;

export interface PaywallDeps {
  accountId: string;
  account: Pick<AccountApi, "get">;
  billing: BillingApi;
  store: StoreApi;
  /** The cloud confirmed Pro for this account. */
  onPro(overview: AccountOverview): void;
}

/**
 * Asks the cloud for the plan after a store event. When the store service does not answer the
 * cloud, the account can still have Pro from the webhook. Null when nothing answers.
 */
export async function readPlanAfterStore(
  billing: Pick<BillingApi, "sync">,
  account: Pick<AccountApi, "get">
): Promise<AccountOverview | null> {
  try {
    return await billing.sync();
  } catch {
    return account.get().catch(() => null);
  }
}

/**
 * True while the paywall must stay on the screen, also when another read already turned the plan to
 * Pro. So the user always sees the result of a purchase before the app opens.
 */
export function holdsPaywall(state: PaywallState): boolean {
  if (state.view === "success") return !state.closing;
  return state.view !== "plans" || state.busy !== null;
}

/**
 * The purchase flow of one account. The store sheet says that the user paid. Only the cloud says
 * that the account has Pro. After a charge, no path opens a second purchase.
 */
export class PaywallStore {
  private state: PaywallState = INITIAL_PAYWALL;
  private readonly listeners = new Set<() => void>();
  private appState: NativeEventSubscription | null = null;
  private timers: ReturnType<typeof setTimeout>[] = [];
  /** Changes when the paywall closes. An answer from an older run changes nothing. */
  private run = 0;

  constructor(private readonly deps: PaywallDeps) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  getSnapshot = () => this.state;

  /** The paywall screen opened. */
  start = () => {
    this.run += 1;
    this.appState = AppState.addEventListener("change", next => {
      if (next === "active") this.handleForeground();
    });
    void this.loadPlans();
  };

  /** The paywall screen closed. */
  stop = () => {
    this.run += 1;
    this.appState?.remove();
    this.appState = null;
    this.clearTimers();
    this.set(INITIAL_PAYWALL);
  };

  /** Loads the plans. A purchase that the store already charged continues instead. */
  loadPlans = async (): Promise<void> => {
    const { run } = this;
    const { accountId, store } = this.deps;
    this.patchPlans({ plans: { status: "loading" }, notice: null });
    const [products, owned] = await Promise.all([
      store.products(accountId).catch((): StoreProduct[] => []),
      store.ownsPro(accountId).catch(() => false),
    ]);
    if (run !== this.run || this.state.view !== "plans") return;
    if (owned && this.state.busy === null) {
      this.finish();
      return;
    }
    this.patchPlans({
      plans: products.length > 0 ? { status: "ready", products } : { status: "unavailable" },
    });
  };

  subscribeTo = async (product: StoreProduct): Promise<void> => {
    if (!this.isIdle()) return;
    const { run } = this;
    const { accountId, billing, store } = this.deps;
    this.patchPlans({ busy: "purchase", notice: null });
    let allowed: boolean;
    try {
      ({ allowed } = await billing.purchaseIntent());
    } catch {
      if (run === this.run) this.endBusy("offline");
      return;
    }
    if (run !== this.run) return;
    if (!allowed) {
      await this.openWithExistingPro(run);
      return;
    }
    const outcome = await store
      .purchase(accountId, product)
      .catch((): StorePurchaseOutcome => ({ kind: "failed", reason: "unknown" }));
    if (run === this.run) await this.handlePurchase(run, outcome);
  };

  restore = async (): Promise<void> => {
    if (!this.isIdle()) return;
    this.patchPlans({ busy: "restore", notice: null });
    await this.restoreFromStore(this.run);
  };

  /** Pending or timeout: asks the cloud once more, from a tap or the foreground. */
  checkAgain = async (): Promise<void> => {
    const { view } = this.state;
    if ((view !== "pending" && view !== "timeout") || this.state.checking) return;
    const { run } = this;
    const { accountId, account, billing, store } = this.deps;
    this.set({ view, checking: true });
    const overview = await readPlanAfterStore(billing, account);
    if (run !== this.run || this.state.view !== view) return;
    if (overview?.plan === "pro") {
      this.succeed(overview);
      return;
    }
    // The store confirmed the pending payment, and the cloud follows.
    const confirmed = view === "pending" && (await store.ownsPro(accountId).catch(() => false));
    if (run !== this.run || this.state.view !== view) return;
    if (confirmed) this.finish();
    else this.set({ view, checking: false });
  };

  /** Leaves the pending view. The store refuses a second purchase while the first one waits. */
  seePlans = () => {
    if (this.state.view !== "pending") return;
    this.set(INITIAL_PAYWALL);
    void this.loadPlans();
  };

  /** Closes "You have Pro". The app opens because the plan is already Pro. */
  finishSuccess = () => {
    if (this.state.view === "success") this.set({ view: "success", closing: true });
  };

  private handleForeground() {
    const { state } = this;
    if (state.view === "pending" || state.view === "timeout") void this.checkAgain();
    else if (state.view !== "plans" || state.busy !== null) return;
    else if (state.plans.status === "unavailable") void this.loadPlans();
    else if (state.plans.status === "ready") void this.resumeOwnedPurchase();
  }

  /**
   * Android reports a cancel when the user leaves the store sheet for a bank app, also when the
   * payment succeeds later. So the return to the app asks the store again.
   */
  private async resumeOwnedPurchase(): Promise<void> {
    const { run } = this;
    const owned = await this.deps.store.ownsPro(this.deps.accountId).catch(() => false);
    if (run === this.run && owned && this.isIdle()) this.finish();
  }

  private async handlePurchase(run: number, outcome: StorePurchaseOutcome): Promise<void> {
    switch (outcome.kind) {
      case "purchased":
        this.finish();
        return;
      case "pending":
        this.set({ view: "pending", checking: false });
        return;
      case "already_owned":
        await this.restoreFromStore(run);
        return;
      // US-003.EC-1: the paywall stays, with no error.
      case "cancelled":
        this.endBusy(null);
        return;
      case "other_account":
        this.endBusy("other_account");
        return;
      case "failed":
        this.endBusy(outcome.reason === "unknown" ? "purchase_failed" : outcome.reason);
    }
  }

  private async restoreFromStore(run: number): Promise<void> {
    const outcome = await this.deps.store
      .restore(this.deps.accountId)
      .catch((): StoreRestoreOutcome => ({ kind: "failed", reason: "unknown" }));
    if (run !== this.run) return;
    switch (outcome.kind) {
      case "restored":
        this.finish();
        return;
      case "none":
        this.endBusy("restore_none");
        return;
      case "other_account":
        this.endBusy("other_account");
        return;
      case "failed":
        this.endBusy(outcome.reason === "offline" ? "offline" : "restore_failed");
    }
  }

  /** The cloud refused the purchase because the account has Pro from another place (US-003.EC-4). */
  private async openWithExistingPro(run: number): Promise<void> {
    const overview = await this.deps.account.get().catch(() => null);
    if (run !== this.run) return;
    this.endBusy(overview?.plan === "pro" ? null : "offline");
    if (overview?.plan === "pro") this.deps.onPro(overview);
  }

  /** Polls `store-sync` until the cloud says Pro or the time ends. */
  private finish() {
    const { run } = this;
    this.clearTimers();
    this.set({ view: "finishing", slow: false });
    this.after(FINISHING_SLOW_MS, () => {
      if (this.state.view === "finishing") this.set({ view: "finishing", slow: true });
    });
    this.after(FINISHING_TIMEOUT_MS, () => {
      this.clearTimers();
      this.set({ view: "timeout", checking: false });
    });
    const poll = async () => {
      const overview = await readPlanAfterStore(this.deps.billing, this.deps.account);
      if (run !== this.run) return;
      const waiting = this.state.view === "finishing" || this.state.view === "timeout";
      if (waiting && overview?.plan === "pro") this.succeed(overview);
      else if (this.state.view === "finishing") this.after(FINISHING_POLL_MS, () => void poll());
    };
    void poll();
  }

  private succeed(overview: AccountOverview) {
    this.clearTimers();
    // The view changes first: it keeps the paywall open when the plan turns to Pro.
    this.set({ view: "success", closing: false });
    this.deps.onPro(overview);
  }

  private isIdle(): boolean {
    return this.state.view === "plans" && this.state.busy === null;
  }

  private endBusy(notice: PaywallNotice | null) {
    this.patchPlans({ busy: null, notice });
  }

  private patchPlans(patch: Partial<Omit<Extract<PaywallState, { view: "plans" }>, "view">>) {
    if (this.state.view === "plans") this.set({ ...this.state, ...patch });
  }

  private after(ms: number, callback: () => void) {
    this.timers.push(setTimeout(callback, ms));
  }

  private clearTimers() {
    for (const timer of this.timers) clearTimeout(timer);
    this.timers = [];
  }

  private set(state: PaywallState) {
    this.state = state;
    for (const listener of this.listeners) listener();
  }
}
