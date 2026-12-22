import type {
  AccountDevice,
  AccountDeviceKind,
  AccountOverview,
  AccountSubscription,
  StoreSource,
  SubscriptionManage,
  SubscriptionSource,
} from "@/data/account";

/** The fields of `AccountSummary` (`internal/remoteproto/account.go`) that the phone reads. */
export interface WireAccount {
  plan: string;
  payment_issue?: boolean;
  subscription?: {
    source: string;
    interval?: string | null;
    current_period_end?: string | null;
    cancel_at_period_end?: boolean;
    manage?: string;
  } | null;
}

/** `AccountDevice` in `internal/remoteproto/account.go`. */
export interface WireDevice {
  id: string;
  name: string;
  kind: string;
  last_seen_at: string;
  this_device: boolean;
  platform?: string;
  model?: string;
}

const SOURCES: readonly SubscriptionSource[] = ["stripe", "apple", "google_play", "complimentary"];
const MANAGE: readonly SubscriptionManage[] = ["stripe_portal", "store", "none"];
const KINDS: readonly AccountDeviceKind[] = ["desktop", "cli", "browser", "mobile"];

export function toSubscriptionSource(value: unknown): SubscriptionSource | null {
  return SOURCES.find(source => source === value) ?? null;
}

export function toStoreSource(value: unknown): StoreSource | null {
  return value === "apple" || value === "google_play" ? value : null;
}

function toSubscription(wire: WireAccount["subscription"]): AccountSubscription | null {
  const source = toSubscriptionSource(wire?.source);
  // A source that this version does not know cannot name its owner or its page.
  if (!wire || !source) return null;
  return {
    source,
    interval: wire.interval === "month" || wire.interval === "year" ? wire.interval : null,
    currentPeriodEnd: wire.current_period_end ?? null,
    cancelAtPeriodEnd: wire.cancel_at_period_end ?? false,
    manage: MANAGE.find(manage => manage === wire.manage) ?? "none",
  };
}

export function toAccountOverview(wire: WireAccount): AccountOverview {
  return {
    plan: wire.plan === "pro" ? "pro" : "free",
    paymentIssue: wire.payment_issue ?? false,
    subscription: toSubscription(wire.subscription),
  };
}

export function toAccountDevice(wire: WireDevice): AccountDevice {
  return {
    id: wire.id,
    name: wire.name,
    // Only `mobile` has an action, so an unknown kind reads as a device that a phone cannot change.
    kind: KINDS.find(kind => kind === wire.kind) ?? "desktop",
    lastSeenAt: wire.last_seen_at,
    thisDevice: wire.this_device,
    platform: wire.platform === "ios" || wire.platform === "android" ? wire.platform : null,
    model: wire.model || null,
  };
}
