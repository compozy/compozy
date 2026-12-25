import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/account";
import { getLocalTimezone } from "@compozy/ui";
import type {
  AccountDeviceFixture,
  AccountPlan,
  AccountProvider,
  AccountSessionSource,
  AccountStateFixture,
  AccountSubscriptionSource,
  AccountTokenFixture,
  ApprovalState,
  DeviceKind,
  PendingApprovalFixture,
  RemoteScope,
} from "@/systems/computers/mocks/remote-computers-types";

import { AccountApiError } from "../adapters/account-api-error";
import type {
  AccountApprovalPayload,
  AccountDevicePayload,
  AccountSignInNoticePayload,
  AccountStatusPayload,
  AccountTokenPayload,
} from "../adapters/account-api";

export function formatRelativeTimeLabel(
  iso: string | null | undefined,
  locale = getLocale()
): string {
  if (!iso) return m.account_never({}, { locale });
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  const diffSeconds = Math.max(0, Math.floor((Date.now() - parsed) / 1000));
  if (diffSeconds < 60) return m.account_now({}, { locale });
  const minutes = Math.floor(diffSeconds / 60);
  if (minutes < 60) return m.account_minutes_m_ago({ minutes }, { locale });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return m.account_hours_h_ago({ hours }, { locale });
  const days = Math.floor(hours / 24);
  return days === 1
    ? m.account_one_day_ago({}, { locale })
    : m.account_days_d_ago(
        { days: days.toLocaleString(locale, { useGrouping: false }) },
        { locale }
      );
}

export function isAccountCloudUnreachableError(error: unknown): boolean {
  if (error instanceof AccountApiError) {
    return error.code === "account_cloud_unreachable" || error.status === 503;
  }
  return false;
}

/** What the device list of the account can show: its rows, a placeholder, or why it has no rows. */
export type AccountDevicesState = "loading" | "ready" | "cloud-unreachable" | "failed";

/** A list that was read once stays readable through a later failure. */
export function accountDevicesState(devices: unknown, error: Error | null): AccountDevicesState {
  if (devices !== undefined) return "ready";
  if (error === null) return "loading";
  return isAccountCloudUnreachableError(error) ? "cloud-unreachable" : "failed";
}

function normalizeProvider(provider: string | undefined): AccountProvider | null {
  if (provider === "github") return "github";
  if (provider === "google") return "google";
  return null;
}

function normalizeSource(source: string | null | undefined): AccountSessionSource {
  if (source === "link" || source === "host_link") return "host_link";
  if (source === "token" || source === "account_token") return "account_token";
  return "session";
}

function normalizeSubscriptionSource(
  source: string | null | undefined
): AccountSubscriptionSource | null {
  switch (source) {
    case "stripe":
    case "complimentary":
    case "apple":
    case "google_play":
      return source;
    default:
      return null;
  }
}

/** Brand name of the app store that bills the subscription. Brand names have no translation. */
export function subscriptionStoreName(
  source: AccountSubscriptionSource | null | undefined
): string | null {
  switch (source) {
    case "apple":
      return "App Store";
    case "google_play":
      return "Google Play";
    default:
      return null;
  }
}

function normalizePlan(plan: string | undefined): AccountPlan {
  return plan === "pro" ? "pro" : "free";
}

function normalizeDeviceKind(kind: string | undefined): DeviceKind {
  if (kind === "browser" || kind === "cli" || kind === "desktop" || kind === "mobile") return kind;
  return "desktop";
}

function normalizeApprovalState(state: string): ApprovalState {
  if (
    state === "pending" ||
    state === "delivering" ||
    state === "approved" ||
    state === "denied" ||
    state === "expired"
  ) {
    return state;
  }
  return "pending";
}

function inferApprovalDeviceKind(deviceName: string): DeviceKind {
  const lower = deviceName.toLowerCase();
  if (lower.includes("iphone") || lower.includes("ipad") || lower.includes("browser")) {
    return "browser";
  }
  if (lower.includes("cli")) return "cli";
  return "desktop";
}

/**
 * Builds a clean signed-out status snapshot preserving only installation-level gate metadata
 * so none of the previous account's profile, device, billing, or notice fields survive sign-out
 * or account deletion (Rule 23, AST-010).
 */
export function buildSignedOutAccountStatus(
  current: AccountStatusPayload | undefined,
  reason: "signed_out" | "account_deleted" = "signed_out"
): AccountStatusPayload | undefined {
  if (!current) return undefined;
  return {
    gate: current.gate,
    grace: current.grace,
    state: "signed_out",
    source: null,
    signed_out_reason: reason,
    pre_account_install: current.pre_account_install,
    installation_linked: false,
    token_name: null,
    signed_in: false,
    email: "",
    name: "",
    provider: "",
    device: null,
    marketing_opt_in: false,
    plan: "free",
    subscription: null,
    remote_computers_used: 0,
    remote_computers_limit: 1,
    cloud_routes_used: 0,
    cloud_routes_limit: 0,
    payment_issue: false,
    recent_sign_ins: [],
  };
}

/** Projects a live `/api/account` response into the `AccountStateFixture` view model. */
export function toAccountView(
  status: AccountStatusPayload,
  options: { cloudUnreachable?: boolean; locale?: Locale } = {}
): AccountStateFixture {
  const plan = normalizePlan(status.plan);
  const subscription = status.subscription ?? null;
  const subscriptionSource = normalizeSubscriptionSource(subscription?.source);
  const subscriptionInterval =
    subscription?.interval === "year" || subscription?.interval === "month"
      ? subscription.interval
      : null;
  const cancelAtPeriodEnd = Boolean(subscription?.cancel_at_period_end);
  const periodEnd = subscription?.current_period_end ?? null;
  const refundEligibleUntil = subscription?.refund_eligible_until ?? null;
  const isComplimentary = subscriptionSource === "complimentary";
  const fallbackName =
    status.name?.trim() ||
    status.email?.split("@")[0] ||
    m.account_account({}, { locale: options.locale });

  return {
    signedIn: status.signed_in,
    accountId: status.email || status.device?.id || "account",
    name: fallbackName,
    email: status.email ?? "",
    provider: normalizeProvider(status.provider),
    source: normalizeSource(status.source),
    tokenName: status.token_name ?? null,
    marketingOptIn: status.marketing_opt_in,
    installationLinked: status.installation_linked,
    plan,
    remoteComputersUsed: status.remote_computers_used,
    remoteComputersLimit: status.remote_computers_limit,
    cloudRoutesUsed: status.cloud_routes_used,
    cloudRoutesLimit: status.cloud_routes_limit,
    paymentIssue: status.payment_issue,
    cancelAtPeriodEnd,
    renewsAt: !cancelAtPeriodEnd && !isComplimentary ? periodEnd : null,
    endsAt: cancelAtPeriodEnd || isComplimentary ? periodEnd : null,
    subscriptionSource,
    subscriptionInterval,
    refundEligibleUntil,
    formerSubscriber: false,
    cloudUnreachable: Boolean(options.cloudUnreachable),
    hostedRouteGraceDaysLeft: null,
  };
}

export const COMPOZY_TERMS_URL = "https://compozy.com/legal/terms";
export const COMPOZY_PRIVACY_URL = "https://compozy.com/legal/privacy";
export const COMPOZY_REFUNDS_URL = "https://compozy.com/legal/refunds";
export const COMPOZY_WHY_SIGN_IN_URL = "https://compozy.com/docs/account/sign-in";
export const COMPOZY_SUPPORT_MAILTO = "mailto:support@compozy.com";

const REFUND_WINDOW_MS = 14 * 24 * 60 * 60 * 1000;

export interface AccountDeleteProInfo {
  source: AccountSubscriptionSource;
  interval: "year" | "month" | null;
  currentPeriodEnd: string | null;
  refundEligibleUntil: string | null;
}

export interface AccountDeleteProImpact {
  heading: string;
  periodLine: string;
  refundLine: string | null;
  refundEligible: boolean;
  confirmLabel: string;
  showRefundPolicyLink: boolean;
}

function formatUtcFullDate(iso: string | null, locale: Locale): string | null {
  if (!iso) return null;
  const parsed = new Date(iso);
  if (Number.isNaN(parsed.getTime())) return null;
  return parsed.toLocaleDateString(locale, {
    month: "short",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });
}

function formatUtcShortDate(ms: number, locale: Locale): string {
  return new Date(ms).toLocaleDateString(locale, {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
}

/**
 * Projects an active Pro subscription into the exact copy required by `_uiux.md` U3,
 * US-028 AC-4/EC-1, and Rule 27 (reused by S15's Delete account dialog).
 */
export function describeDeleteAccountProImpact(
  subscription: AccountDeleteProInfo,
  now: Date = new Date(),
  locale = getLocale()
): AccountDeleteProImpact {
  const store = subscriptionStoreName(subscription.source);
  if (store) {
    return {
      heading: m.account_your_store_subscription_stays_active({ store }, { locale }),
      periodLine: m.account_cancel_the_store_subscription_to_stop_payments({ store }, { locale }),
      refundLine: null,
      refundEligible: false,
      confirmLabel: m.account_delete_account({}, { locale }),
      showRefundPolicyLink: false,
    };
  }

  const heading = m.account_deleting_your_account_also_cancels_pro({}, { locale });
  const confirmLabel = m.account_delete_account_and_cancel_pro({}, { locale });

  if (subscription.source === "complimentary") {
    return {
      heading,
      periodLine: m.account_your_complimentary_pro_ends_now({}, { locale }),
      refundLine: null,
      refundEligible: false,
      confirmLabel,
      showRefundPolicyLink: false,
    };
  }

  const intervalSuffix =
    subscription.interval === "year"
      ? m.account_annual_suffix({}, { locale })
      : subscription.interval === "month"
        ? m.account_monthly_suffix({}, { locale })
        : "";
  const paidUntil = formatUtcFullDate(subscription.currentPeriodEnd, locale);
  const periodLine = paidUntil
    ? m.account_pro_interval_suffix_is_paid_until_paid_until(
        {
          interval_suffix: intervalSuffix,
          paid_until: paidUntil,
        },
        { locale }
      )
    : m.account_pro_interval_suffix_ends_now({ interval_suffix: intervalSuffix }, { locale });

  const refundUntilMs = subscription.refundEligibleUntil
    ? Date.parse(subscription.refundEligibleUntil)
    : Number.NaN;
  const refundEligible = !Number.isNaN(refundUntilMs) && refundUntilMs > now.getTime();
  const refundLine = refundEligible
    ? m.account_your_last_payment_on_format_utc_short_date(
        {
          format_utc_short_date: formatUtcShortDate(refundUntilMs - REFUND_WINDOW_MS, locale),
        },
        { locale }
      )
    : m.account_refunds_cover_14_days_after_a_payment_so({}, { locale });

  return {
    heading,
    periodLine,
    refundLine,
    refundEligible,
    confirmLabel,
    showRefundPolicyLink: true,
  };
}

/** Extracts `AccountDeleteProInfo` when the account has active Pro entitlement. */
export function accountDeleteProInfoFromView(
  account: AccountStateFixture
): AccountDeleteProInfo | null {
  if (account.plan !== "pro") return null;
  return {
    source: account.subscriptionSource ?? "stripe",
    interval: account.subscriptionInterval ?? null,
    currentPeriodEnd: account.endsAt ?? account.renewsAt,
    refundEligibleUntil: account.refundEligibleUntil ?? null,
  };
}

/** Maps billing API errors to plain product copy from `_dx.md`. */
export function describeBillingApiError(
  error: unknown,
  fallback: string,
  locale: Locale = getLocale()
): string {
  if (error instanceof AccountApiError) {
    switch (error.code) {
      case "account_unavailable":
        return m.account_service_unavailable({}, { locale });
      case "account_cloud_unreachable":
      case "cloud_unavailable":
        return m.account_cant_reach_compozy_cloud_local_work_is_unaffected({}, { locale });
      case "account_suspended":
        return m.account_this_account_is_suspended_contact_support_compozy_com({}, { locale });
      case "account_deleting":
        return m.account_your_account_is_being_deleted_try_again_in({}, { locale });
      case "account_token_local_only":
        return m.account_account_tokens_unlock_local_use_only_sign_in({}, { locale });
      case "rate_limited":
        return m.account_too_many_requests_try_again_in_a_moment({}, { locale });
      case "already_pro":
        return m.account_youre_already_on_pro({}, { locale });
      default:
        return error.message || fallback;
    }
  }
  return error instanceof Error ? error.message : fallback;
}

/** Projects a live `/api/account/devices` item into `AccountDeviceFixture`. */
export function toAccountDeviceView(
  device: AccountDevicePayload,
  scopesOnLocal: readonly RemoteScope[] = [],
  locale = getLocale()
): AccountDeviceFixture {
  return {
    id: device.id,
    name: device.name,
    kind: normalizeDeviceKind(device.kind),
    model: device.model?.trim() || undefined,
    admin: device.admin,
    thisDevice: device.this_device,
    lastSeenAt: device.last_seen_at,
    lastSeenLabel: formatRelativeTimeLabel(device.last_seen_at, locale),
    keyFingerprint: "",
    scopesOnLocal,
  };
}

/** Projects a live `/api/account/approvals` item into `PendingApprovalFixture`. */
export function toPendingApprovalView(
  approval: AccountApprovalPayload,
  computerNameById: ReadonlyMap<string, string>,
  locale = getLocale()
): PendingApprovalFixture {
  const applied = approval.applied_result;
  const appliedResult =
    applied === "approved" || applied === "denied" || applied === "expired" ? applied : null;
  const state = appliedResult ?? normalizeApprovalState(approval.state);

  return {
    id: approval.id,
    computerId: approval.computer_id,
    computerName: computerNameById.get(approval.computer_id) ?? approval.computer_id,
    deviceName: approval.device_name,
    deviceKind: inferApprovalDeviceKind(approval.device_name),
    keyFingerprint: approval.key_fingerprint,
    createdAt: approval.created_at,
    createdLabel: formatRelativeTimeLabel(approval.created_at, locale),
    state,
    appliedResult,
    canDecide: approval.can_decide,
  };
}

export interface AccountSignInNoticeView {
  deviceId: string;
  name: string;
  kind: DeviceKind;
  location: string;
  at: string;
  whenLabel: string;
}

/** Projects a live `/api/account` `recent_sign_ins` entry into the U3 notice view model. */
export function toAccountSignInNoticeView(
  notice: AccountSignInNoticePayload,
  locale = getLocale()
): AccountSignInNoticeView {
  return {
    deviceId: notice.device_id,
    name: notice.name,
    kind: normalizeDeviceKind(notice.kind),
    location: notice.location,
    at: notice.at,
    whenLabel: formatRelativeTimeLabel(notice.at, locale),
  };
}

/** Projects a live `/api/account/tokens` item into `AccountTokenFixture`. */
export function toAccountTokenView(
  token: AccountTokenPayload,
  locale = getLocale()
): AccountTokenFixture {
  return {
    id: token.id,
    name: token.name,
    createdLabel: "",
    lastUsedLabel: token.last_used_at ? formatRelativeTimeLabel(token.last_used_at, locale) : null,
  };
}

/** Formats a grace-period deadline (`Dec 3, 14:00`) in the time zone of the reader. */
export function formatGraceUntil(iso: string | null | undefined, locale = getLocale()): string {
  if (!iso) return m.account_later({}, { locale });
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString(locale, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone: getLocalTimezone(),
  });
}
