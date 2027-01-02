import type { CompozyBridgeNative } from "compozy-bridge";

import type { KeyValueStore } from "@/data/key-value-store";
import {
  DEFAULT_NOTIFICATION_PREFS,
  type NotificationPermission,
  type NotificationPrefs,
} from "@/data/notifications";

export type PushEnvironment = "production" | "sandbox";

export interface PushRegistrationDeps {
  platform: "apns" | "fcm";
  environment(): Promise<PushEnvironment>;
  permission(): Promise<NotificationPermission>;
  /** The APNs or FCM token of this install. */
  deviceToken(): Promise<string>;
  keys: Pick<CompozyBridgeNative, "generatePushKey" | "pushPublicKey" | "signPushAttestation">;
  cloudFetch(path: string, init?: RequestInit): Promise<Response>;
  store: KeyValueStore;
}

const PATH = "/v1/devices/self/push";

const KEY_PREFS = "notifications.prefs";
/** The device ID that the push key belongs to. */
const KEY_KEY_DEVICE = "notifications.key_device";
/** The device ID of the last registration that the cloud took. */
const KEY_REGISTERED = "notifications.registered_device";

/** An older cloud refuses a body with a field that it does not know. */
const UNKNOWN_FIELD = "invalid_request";

/** The waits after a failed registration. The last one repeats. */
export const RETRY_DELAYS_MS = [15_000, 60_000, 5 * 60_000];

/** Reads the stored choices. A damaged value gives the defaults. */
function parsePrefs(stored: string | undefined): NotificationPrefs {
  if (!stored) return DEFAULT_NOTIFICATION_PREFS;
  try {
    const value = JSON.parse(stored) as Partial<Record<keyof NotificationPrefs, unknown>> | null;
    if (typeof value?.needsYou !== "boolean" || typeof value.finished !== "boolean") {
      return DEFAULT_NOTIFICATION_PREFS;
    }
    const muted = Array.isArray(value.mutedComputers) ? value.mutedComputers : [];
    return {
      needsYou: value.needsYou,
      finished: value.finished,
      // A choice from before this switch has no value, which means off.
      notices: value.notices === true,
      mutedComputers: muted.filter((id): id is string => typeof id === "string"),
    };
  } catch {
    return DEFAULT_NOTIFICATION_PREFS;
  }
}

/**
 * Registers this phone for push notifications (US-020, ADR-004). The cloud keeps one registration
 * for each device, and each sign-in makes a new device. So every start registers, also when the
 * platform token did not change. Work runs one step at a time, in order.
 */
export class PushRegistration {
  private deviceId: string | null = null;
  private queue: Promise<unknown> = Promise.resolve();
  /** The token of the last attempt. Reading the token reports it again, which is not a change. */
  private attemptedToken: string | null = null;
  private attemptedPermission: NotificationPermission | null = null;
  private failures = 0;
  private retryTimer: ReturnType<typeof setTimeout> | null = null;

  constructor(private readonly deps: PushRegistrationDeps) {}

  /** Starts for a signed-in device. The function that it returns ends only its own start. */
  start(deviceId: string): () => void {
    this.deviceId = deviceId;
    void this.sync();
    return () => {
      if (this.deviceId === deviceId) this.stop();
    };
  }

  accepts(deviceId: unknown): boolean {
    return this.deviceId !== null && (deviceId == null || deviceId === this.deviceId);
  }

  stop(): void {
    this.deviceId = null;
    this.attemptedToken = null;
    this.attemptedPermission = null;
    this.failures = 0;
    this.clearRetry();
  }

  prefs(): NotificationPrefs {
    return parsePrefs(this.deps.store.getString(KEY_PREFS));
  }

  /** Saves the choices after the cloud takes them, so the switches never show a false state. */
  setPrefs(next: NotificationPrefs): Promise<void> {
    return this.enqueue(async () => {
      const deviceId = this.deviceId;
      if (!deviceId) return;
      const taken = await this.register(next);
      if (this.deviceId === deviceId) this.deps.store.set(KEY_PREFS, JSON.stringify(taken));
      // The switch of the notices moves back. The other choices of this change stay.
      if (taken.notices !== next.notices) throw new Error("The cloud has no agent notices yet.");
    });
  }

  /** Registers with the saved choices. A failure starts a later attempt. */
  sync(): Promise<void> {
    this.clearRetry();
    return this.enqueue(async () => {
      try {
        await this.register(this.prefs());
        this.failures = 0;
      } catch {
        // The reason stays out of the log: a native error text can hold the token.
        this.scheduleRetry();
      }
    });
  }

  /** The platform gave a token. It can be the current one again. */
  tokenChanged(token: string): void {
    void this.enqueue(async () => {
      if (this.deviceId && this.attemptedToken && token !== this.attemptedToken) void this.sync();
    });
  }

  /** The user can change the permission in the system settings while the app is away. */
  async foreground(): Promise<void> {
    if (!this.deviceId) return;
    const permission = await this.deps.permission();
    if (this.retryTimer || permission !== this.attemptedPermission) await this.sync();
  }

  /** Returns the choices that the cloud has now. They differ only for a cloud without notices. */
  private async register(prefs: NotificationPrefs): Promise<NotificationPrefs> {
    const deviceId = this.deviceId;
    if (!deviceId) return prefs;
    const current = () => this.deviceId === deviceId;
    const permission = await this.deps.permission();
    if (!current()) return prefs;
    this.attemptedPermission = permission;
    if (permission !== "granted") {
      await this.unregister(deviceId);
      return prefs;
    }

    const token = await this.deps.deviceToken();
    if (!current()) return prefs;
    this.attemptedToken = token;
    await this.prepareKey(deviceId);
    if (!current()) return prefs;
    let taken = prefs;
    let code = await this.put(token, taken);
    if (code === "invalid_push_attestation" && current()) {
      await this.createKey(deviceId);
      code = await this.put(token, taken);
    }
    if (code === UNKNOWN_FIELD && taken.notices && current()) {
      // The other notifications must not stop because this cloud does not know the notices.
      taken = { ...prefs, notices: false };
      code = await this.put(token, taken);
    }
    if (!current()) return prefs;
    if (code !== null) throw new Error(`The cloud refused the push registration: ${code}.`);
    this.deps.store.set(KEY_REGISTERED, deviceId);
    return taken;
  }

  /** A new device needs a new push key: the device key signs it, and it dies with the sign-in. */
  private async prepareKey(deviceId: string): Promise<void> {
    const owner = this.deps.store.getString(KEY_KEY_DEVICE);
    if (owner === deviceId && (await this.deps.keys.pushPublicKey())) return;
    await this.createKey(deviceId);
  }

  private async createKey(deviceId: string): Promise<void> {
    await this.deps.keys.generatePushKey();
    if (this.deviceId === deviceId) this.deps.store.set(KEY_KEY_DEVICE, deviceId);
  }

  /** Returns null when the cloud took the registration, or its error code. */
  private async put(token: string, prefs: NotificationPrefs): Promise<string | null> {
    const response = await this.deps.cloudFetch(PATH, {
      method: "PUT",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        platform: this.deps.platform,
        environment: await this.deps.environment(),
        token,
        push_attestation: await this.deps.keys.signPushAttestation(),
        prefs: {
          needs_you: prefs.needsYou,
          finished: prefs.finished,
          // An absent field means off. An older cloud then takes the other choices.
          ...(prefs.notices && { notices: true }),
          muted_computers: prefs.mutedComputers,
        },
      }),
    });
    if (response.ok) return null;
    const body = (await response.json().catch(() => null)) as { code?: unknown } | null;
    return typeof body?.code === "string" ? body.code : `http_${response.status}`;
  }

  /** With the permission off, the phone shows nothing, so the computers must not count it. */
  private async unregister(deviceId: string): Promise<void> {
    if (this.deps.store.getString(KEY_REGISTERED) !== deviceId) return;
    const response = await this.deps.cloudFetch(PATH, { method: "DELETE" });
    if (!response.ok) throw new Error(`DELETE ${PATH} returned ${response.status}.`);
    if (this.deviceId === deviceId) this.deps.store.remove(KEY_REGISTERED);
  }

  private scheduleRetry(): void {
    if (!this.deviceId) return;
    this.clearRetry();
    const delay = RETRY_DELAYS_MS[Math.min(this.failures, RETRY_DELAYS_MS.length - 1)];
    this.failures++;
    this.retryTimer = setTimeout(() => void this.sync(), delay);
  }

  private clearRetry(): void {
    if (this.retryTimer) clearTimeout(this.retryTimer);
    this.retryTimer = null;
  }

  private enqueue(work: () => Promise<void>): Promise<void> {
    const result = this.queue.then(work);
    this.queue = result.catch(() => undefined);
    return result;
  }
}
