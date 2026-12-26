// Suite: This computer → Devices view model (toRemoteDeviceView)
// Invariant: The account owns device names, so a device's account name wins over the host's
//            cached name (a rename shows before the host re-reads it); without an account
//            record, or with a blank account name, the host name is kept. The host owns the
//            device kind, because it applies the kind to each request.
// Boundary IN: toRemoteDeviceView.
// Boundary OUT: The host's live account-device lookup (covered by the Go remote suites).

import { describe, expect, it } from "vitest";

import type { AccountDevicePayload } from "@/systems/account";

import type { RemoteDevicePayload } from "../../types";
import { toRemoteDeviceView } from "../remote-device-view";

const REMOTE_DEVICE: RemoteDevicePayload = {
  id: "dev_local",
  name: "MacBook Pro",
  kind: "desktop",
  admin: true,
  pending_approval: false,
  last_seen_at: "2026-11-22T20:44:00Z",
  scopes: ["sessions:operate", "not-a-scope"],
};

function accountDevice(name: string): AccountDevicePayload {
  return {
    id: REMOTE_DEVICE.id,
    name,
    kind: "desktop",
    admin: true,
    this_device: true,
    last_seen_at: "2026-11-22T20:44:00Z",
  };
}

describe("toRemoteDeviceView", () => {
  it("retains both browser grants when the device permissions change", () => {
    const scopes = ["sessions:operate", "browsers:read", "browsers:operate"];
    expect(toRemoteDeviceView({ ...REMOTE_DEVICE, scopes }).scopesOnLocal).toEqual(scopes);
  });

  it("prefers the account device name over the host name", () => {
    const byId = new Map([[REMOTE_DEVICE.id, accountDevice("Work laptop")]]);

    const view = toRemoteDeviceView(REMOTE_DEVICE, "dev_local", byId);

    expect(view.name).toBe("Work laptop");
    expect(view.thisDevice).toBe(true);
    expect(view.scopesOnLocal).toEqual(["sessions:operate"]);
  });

  it("keeps the host name without an account record or with a blank account name", () => {
    expect(toRemoteDeviceView(REMOTE_DEVICE).name).toBe("MacBook Pro");

    const blank = new Map([[REMOTE_DEVICE.id, accountDevice("   ")]]);
    expect(toRemoteDeviceView(REMOTE_DEVICE, null, blank).name).toBe("MacBook Pro");
  });

  it("keeps the host kind over the account kind and falls back to the account model", () => {
    const byId = new Map([
      [REMOTE_DEVICE.id, { ...accountDevice("Pocket"), model: "iPhone 17 Pro" }],
    ]);

    const view = toRemoteDeviceView({ ...REMOTE_DEVICE, kind: "mobile" }, null, byId);

    expect(view.kind).toBe("mobile");
    expect(view.model).toBe("iPhone 17 Pro");
  });
});
