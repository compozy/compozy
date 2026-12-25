import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import type { AccountApprovalPayload, AccountDevicePayload } from "@/systems/account";

import type {
  AccountDeviceFixture,
  DeviceKind,
  PendingApprovalFixture,
  RemoteScope,
} from "../mocks/remote-computers-types";
import type { RemoteDevicePayload } from "../types";

const KNOWN_SCOPES: ReadonlySet<RemoteScope> = new Set([
  "sessions:operate",
  "terminal:operate",
  "files:read",
  "files:write",
  "tasks:operate",
  "settings:write",
  "remote:admin",
]);

function formatRelativeLabel(
  iso: string | null | undefined,
  locale: Locale,
  emptyFallback = m.computers_never({}, { locale })
): string {
  if (!iso) return emptyFallback;
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  const diffSeconds = Math.max(0, Math.floor((Date.now() - parsed) / 1000));
  if (diffSeconds < 60) return m.computers_just_now({}, { locale });
  const minutes = Math.floor(diffSeconds / 60);
  if (minutes < 60) return m.computers_minutes_ago({ minutes }, { locale });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return m.computers_hours_ago({ hours }, { locale });
  return m.computers_days_ago({ value: String(Math.floor(hours / 24)) }, { locale });
}

function normalizeRemoteDeviceKind(kind: string | undefined, name: string): DeviceKind {
  if (kind === "browser" || kind === "cli" || kind === "desktop" || kind === "mobile") return kind;
  const lower = name.toLowerCase();
  if (
    lower.includes("browser") ||
    lower.includes("safari") ||
    lower.includes("chrome") ||
    lower.includes("firefox") ||
    lower.includes("iphone") ||
    lower.includes("ipad")
  ) {
    return "browser";
  }
  if (lower.includes("cli")) return "cli";
  return "desktop";
}

export function toRemoteDeviceView(
  device: RemoteDevicePayload,
  currentDeviceId?: string | null,
  accountDevicesById?: ReadonlyMap<string, AccountDevicePayload>,
  locale: Locale = getLocale()
): AccountDeviceFixture {
  const scopesOnLocal = device.scopes.filter((scope): scope is RemoteScope =>
    KNOWN_SCOPES.has(scope as RemoteScope)
  );
  const accountDevice = accountDevicesById?.get(device.id);
  // The account owns device names; prefer it so a rename shows before the host re-reads it.
  const name = accountDevice?.name.trim() || device.name;
  return {
    id: device.id,
    name,
    // The computer reads the kind from its security snapshot; the account list is the fallback.
    kind: normalizeRemoteDeviceKind(device.kind || accountDevice?.kind, name),
    model: device.model?.trim() || accountDevice?.model?.trim() || undefined,
    admin: device.admin,
    thisDevice: Boolean(currentDeviceId && device.id === currentDeviceId),
    lastSeenAt: device.last_seen_at ?? "",
    lastSeenLabel: formatRelativeLabel(device.last_seen_at, locale),
    keyFingerprint: device.approvals?.[0]?.jkt ?? "",
    scopesOnLocal,
  };
}

export function extractLocalPendingApprovals(
  devices: readonly RemoteDevicePayload[],
  options: {
    accountApprovals?: readonly AccountApprovalPayload[];
    accountDevicesById?: ReadonlyMap<string, AccountDevicePayload>;
    localComputerId?: string | null;
    localComputerName?: string;
    currentDeviceIsAdmin?: boolean;
  } = {},
  locale: Locale = getLocale()
): PendingApprovalFixture[] {
  const byId = new Map<string, PendingApprovalFixture>();
  const localComputerId = options.localComputerId?.trim() || "";
  const localComputerName = options.localComputerName || m.computers_this_computer({}, { locale });

  for (const device of devices) {
    const accountDevice = options.accountDevicesById?.get(device.id);
    for (const approval of device.approvals ?? []) {
      if (approval.state !== "pending") continue;
      const deviceName = approval.name || device.name;
      byId.set(approval.id, {
        id: approval.id,
        computerId: localComputerId || "local",
        computerName: localComputerName,
        deviceName,
        deviceKind: normalizeRemoteDeviceKind(accountDevice?.kind, deviceName),
        keyFingerprint: approval.jkt,
        createdAt: approval.created_at,
        createdLabel: formatRelativeLabel(approval.created_at, locale),
        state: "pending",
        appliedResult: null,
        canDecide: true,
      });
    }
  }

  for (const approval of options.accountApprovals ?? []) {
    if (localComputerId && approval.computer_id !== localComputerId) continue;
    if (approval.state !== "pending" && approval.state !== "delivering") continue;
    const isDelivering = approval.state === "delivering";
    const existing = byId.get(approval.id);
    const deviceName =
      approval.device_name || existing?.deviceName || m.computers_unknown_device({}, { locale });
    byId.set(approval.id, {
      id: approval.id,
      computerId: approval.computer_id,
      computerName: localComputerName,
      deviceName,
      deviceKind: normalizeRemoteDeviceKind(undefined, deviceName),
      keyFingerprint: approval.key_fingerprint || existing?.keyFingerprint || "",
      createdAt: approval.created_at,
      createdLabel: formatRelativeLabel(approval.created_at, locale),
      state: isDelivering ? "delivering" : "pending",
      appliedResult: null,
      canDecide: existing ? true : Boolean(options.currentDeviceIsAdmin),
    });
  }

  return Array.from(byId.values());
}
