import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_lock";
import type { AppStateStatus } from "react-native";

import type { AppLockApi, BiometricsApi } from "@/data/data-source";
import type { BiometricCapability, BiometricResult } from "@/data/types";

import {
  allowsPasscode,
  applyUnlockResult,
  initialLockScreenState,
  needsApprovalRecheck,
  shouldLockAtLaunch,
  shouldLockOnResume,
  syncLockScreenState,
  type LockScreenState,
} from "./app-lock";

const KEY_ENABLED = "lock.enabled";
const KEY_BACKGROUNDED_AT = "lock.backgrounded_at";
const KEY_LAST_CHECK_AT = "lock.last_check_at";

const FIRST_PROMPT = initialLockScreenState("biometric");

export interface AppLockDeps extends AppLockApi {
  biometrics: BiometricsApi;
}

interface LockState {
  /** The lock protects a signed-in session only. The sign-in screen never locks. */
  active: boolean;
  enabled: boolean;
  locked: boolean;
  /** Null until the phone answers. */
  capability: BiometricCapability | null;
  away: "background" | "inactive" | null;
  screen: LockScreenState;
  checking: boolean;
}

export interface AppLockSnapshot {
  active: boolean;
  enabled: boolean;
  /** False when the phone has no biometrics and no passcode, so nothing can lock the app. */
  available: boolean;
  /** What hides the app: nothing, the privacy cover, or the lock screen. */
  overlay: "none" | "cover" | "lock";
  screen: LockScreenState;
  /** True while the system check shows. */
  checking: boolean;
}

function toSnapshot(state: LockState): AppLockSnapshot {
  const { active, enabled, locked, capability, away, screen, checking } = state;
  const available = capability !== "none";
  const holdsLock = active && enabled && locked && available;
  const showsLock = holdsLock && capability !== null;
  // The system check itself makes the app inactive. It hides nothing, so no cover then.
  const hidden = away === "background" || (away === "inactive" && !checking);
  const showsCover = active && enabled && (hidden || holdsLock);
  return {
    active,
    enabled,
    available,
    overlay: showsLock ? "lock" : showsCover ? "cover" : "none",
    screen,
    checking,
  };
}

/**
 * App lock (US-008, Business Rules 25, 34, and 36). An external store: AppLockProvider feeds it the
 * session and the app state, and draws its snapshot. The setting and the lock times survive the
 * process, so a locked app stays locked after the user or the system closes it.
 */
export class AppLock {
  private state: LockState = {
    active: false,
    enabled: true,
    locked: false,
    capability: null,
    away: null,
    screen: FIRST_PROMPT,
    checking: false,
  };
  private snapshot = toSnapshot(this.state);
  private readonly listeners = new Set<() => void>();
  private backgroundedAt: number | null = null;
  /** One system check at a time. */
  private checkRuns = false;
  /** Advances at each session start and end. An older check must not change the new session. */
  private session = 0;

  constructor(private readonly deps: AppLockDeps) {}

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  getSnapshot = (): AppLockSnapshot => this.snapshot;

  /**
   * Protects a signed-in session. `restored`: the session is older than this launch, so it starts
   * locked unless the app was away for less than 5 minutes. A new sign-in starts unlocked.
   * `background`: a push started the app, and nobody sees it yet. The time away then continues.
   */
  start({ restored, background = false }: { restored: boolean; background?: boolean }): void {
    const { store, now, setSecureRecents } = this.deps;
    this.session++;
    // App lock is on by default (US-008.AC-1).
    const enabled = store.getBoolean(KEY_ENABLED) ?? true;
    const backgroundedAt = store.getNumber(KEY_BACKGROUNDED_AT) ?? null;
    setSecureRecents(enabled);
    this.backgroundedAt = background ? backgroundedAt : null;
    this.update({
      active: true,
      enabled,
      locked: restored && shouldLockAtLaunch({ enabled, backgroundedAt, now: now() }),
      screen: syncLockScreenState(FIRST_PROMPT, this.state.capability ?? "biometric"),
    });
    void this.readCapability();
  }

  /** The session ended: the next account starts with app lock on and with no earlier check. */
  stop(): void {
    // Before the first start, the stored values belong to a session that is still loading.
    if (!this.state.active) return;
    this.session++;
    for (const key of [KEY_ENABLED, KEY_BACKGROUNDED_AT, KEY_LAST_CHECK_AT]) {
      this.deps.store.remove(key);
    }
    this.backgroundedAt = null;
    this.deps.setSecureRecents(true);
    this.update({ active: false, enabled: true, locked: false, screen: FIRST_PROMPT });
  }

  handleAppState = (next: AppStateStatus): void => {
    if (next === "inactive") {
      this.update({ away: "inactive" });
      return;
    }
    if (next === "background") {
      if (this.state.active) this.recordBackground();
      this.update({ away: "background" });
      return;
    }
    if (next !== "active") return;
    const lock =
      this.state.active &&
      shouldLockOnResume({
        enabled: this.state.enabled,
        backgroundedAt: this.backgroundedAt,
        now: this.deps.now(),
      });
    this.backgroundedAt = null;
    this.update({ away: null, locked: this.state.locked || lock });
    // The user can change the phone's security settings while the app is away.
    if (this.state.active) void this.readCapability();
  };

  /** Runs the system check of the lock screen. */
  async unlock(): Promise<void> {
    if (this.checkRuns) return;
    const session = this.session;
    let { screen } = this.state;
    const ask = () =>
      this.deps.biometrics.authenticate(m.mobile_lock_unlock_reason({}, { locale: getLocale() }), {
        allowPasscode: allowsPasscode(screen),
      });
    const result = await this.check(async () => {
      const first = await ask();
      if (first !== "passcode_required" || screen.kind !== "prompt") return first;
      // The user chose the passcode, or the system blocked biometrics: ask for it now.
      screen = applyUnlockResult(screen, first).state;
      return ask();
    });
    if (session !== this.session) return;
    const next = applyUnlockResult(screen, result);
    if (next.unlocked) {
      // A phone without biometrics keeps asking for the passcode at the next lock.
      const shown = this.state.screen;
      this.update({
        locked: false,
        screen: shown.kind === "no_biometrics" ? shown : FIRST_PROMPT,
      });
      return;
    }
    this.update({ screen: next.state });
    if (result === "unavailable") await this.readCapability();
  }

  /** Turns app lock on or off. Off needs a biometric or passcode check (US-008.AC-3). */
  async setEnabled(enabled: boolean): Promise<void> {
    if (enabled === this.state.enabled) return;
    const session = this.session;
    if (!enabled) {
      const reason = m.mobile_lock_turn_off_reason({}, { locale: getLocale() });
      if (!(await this.confirm(reason, { always: true }))) return;
    }
    if (session !== this.session) return;
    this.deps.store.set(KEY_ENABLED, enabled);
    this.deps.setSecureRecents(enabled);
    this.update({ enabled, locked: false });
  }

  /** True when a decision needs a new check: the last one is older than 1 minute (US-008.AC-2). */
  needsRecheck(): boolean {
    return needsApprovalRecheck({
      enabled: this.state.enabled && this.snapshot.available,
      lastCheckAt: this.deps.store.getNumber(KEY_LAST_CHECK_AT) ?? null,
      now: this.deps.now(),
    });
  }

  /** Records a passed check, so decisions within 1 minute skip the prompt. */
  recordCheck(): void {
    this.deps.store.set(KEY_LAST_CHECK_AT, this.deps.now());
  }

  /**
   * Asks for biometrics or the passcode before a decision, when one is due. `always` asks whatever
   * the setting and the last check are (account deletion). True means that the user may continue.
   */
  async confirm(reason: string, { always = false } = {}): Promise<boolean> {
    if (!always && !this.needsRecheck()) return true;
    if (this.checkRuns) return false;
    const result = await this.check(() =>
      this.deps.biometrics.authenticate(reason, { allowPasscode: true })
    );
    return result === "success";
  }

  /**
   * Runs work that shows another system check, such as the one of an approval key. Without it, the
   * privacy cover hides the app behind that check. It does not count as a check of the app lock.
   */
  async whileChecking<T>(work: () => Promise<T>): Promise<T> {
    this.update({ checking: true });
    try {
      return await work();
    } finally {
      this.update({ checking: false });
    }
  }

  private async check(ask: () => Promise<BiometricResult>): Promise<BiometricResult> {
    const session = this.session;
    this.checkRuns = true;
    this.update({ checking: true });
    // A broken system prompt counts as a failed check.
    const result = await ask().catch((): BiometricResult => "failed");
    this.checkRuns = false;
    if (session === this.session && result === "success") this.recordCheck();
    this.update({ checking: false });
    return result;
  }

  /**
   * A locked app stores no background time. A new time would let someone close the locked app,
   * open it again within 5 minutes, and skip the lock.
   */
  private recordBackground(): void {
    this.backgroundedAt ??= this.deps.now();
    if (this.state.locked) this.deps.store.remove(KEY_BACKGROUNDED_AT);
    else this.deps.store.set(KEY_BACKGROUNDED_AT, this.backgroundedAt);
  }

  private async readCapability(): Promise<void> {
    // A phone that cannot answer stays locked behind its passcode.
    const capability = await this.deps.biometrics.capability().catch(() => "passcode" as const);
    this.update({ capability, screen: syncLockScreenState(this.state.screen, capability) });
  }

  private update(patch: Partial<LockState>): void {
    this.state = { ...this.state, ...patch };
    const next = toSnapshot(this.state);
    const keys = Object.keys(next) as Array<keyof AppLockSnapshot>;
    if (keys.every(key => next[key] === this.snapshot[key])) return;
    this.snapshot = next;
    for (const listener of this.listeners) listener();
  }
}
