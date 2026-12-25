// Suite: Settings → Account → Devices rows
// Invariant: Every device row, including This device, shows Rename. A device trusted for admin
//            may rename any device; any other device may rename only itself, and other rows
//            keep Rename disabled behind the admin-only title. A phone row reads as Phone,
//            with its hardware model when the account knows it. A list that was not read
//            shows no count: it holds the place of a row, waits for Compozy Cloud, or offers
//            another read.
// Boundary IN: AccountDevicesSection and the state it derives from the device read.
// Boundary OUT: Rename dialog validation (settings-rename-dialog suite) and the PATCH mutation
//               (use-account-device-mutations suite).

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { ACCOUNT_DEVICES } from "@/systems/computers/mocks/remote-computers-fixtures";
import { ACCOUNT_NON_ADMIN_DEVICES } from "@/systems/computers/mocks/remote-computers-fixtures-lane-a";
import type { AccountDeviceFixture } from "@/systems/computers/mocks/remote-computers-types";

import { AccountApiError } from "../../adapters/account-api";
import { accountDevicesState } from "../../lib/account-view";
import { AccountDevicesSection } from "../account-devices-section";

function renderSection(devices: readonly AccountDeviceFixture[], currentDeviceIsAdmin: boolean) {
  const onRequestRename = vi.fn();
  render(
    <AccountDevicesSection
      currentDeviceIsAdmin={currentDeviceIsAdmin}
      devices={devices}
      onRequestRename={onRequestRename}
      onRequestRevoke={vi.fn()}
      onToggleAdmin={vi.fn()}
    />
  );
  return { onRequestRename };
}

function renameButtonFor(deviceId: string) {
  const row = document.querySelector<HTMLElement>(`[data-device-id="${deviceId}"]`);
  if (!row) throw new Error(`missing row ${deviceId}`);
  return within(row).getByRole("button", { name: "Rename" });
}

function renderUnreadSection(error: Error | null) {
  const onRetry = vi.fn();
  render(
    <AccountDevicesSection
      currentDeviceIsAdmin
      devices={[]}
      onRequestRename={vi.fn()}
      onRequestRevoke={vi.fn()}
      onRetry={onRetry}
      onToggleAdmin={vi.fn()}
      state={accountDevicesState(undefined, error)}
    />
  );
  return { onRetry };
}

describe("AccountDevicesSection without a list", () => {
  it("holds the place of a row while the list loads", () => {
    renderUnreadSection(null);

    expect(screen.getByRole("heading", { name: "Devices" })).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("Loading devices");
  });

  it("waits for Compozy Cloud during an outage and leaves the retry to the page banner", () => {
    renderUnreadSection(
      new AccountApiError("Can't reach Compozy Cloud.", 503, "account_cloud_unreachable")
    );

    expect(screen.getByRole("heading", { name: "Devices" })).toBeInTheDocument();
    expect(
      screen.getByText("Your devices show here when Compozy Cloud answers again.")
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Try again" })).not.toBeInTheDocument();
  });

  it("reports any other failure and reads the list again on request", async () => {
    const user = userEvent.setup();
    const { onRetry } = renderUnreadSection(new Error("read failed"));

    expect(screen.getByRole("heading", { name: "Devices" })).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't load your devices.");
    await user.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalledOnce();
  });
});

describe("AccountDevicesSection kind label", () => {
  it("names a phone with its model, or as Phone without one", () => {
    const base = ACCOUNT_DEVICES.find(device => !device.thisDevice)!;
    renderSection(
      [
        { ...base, id: "dev_phone_model", kind: "mobile", model: "iPhone 17 Pro" },
        { ...base, id: "dev_phone_plain", kind: "mobile", model: undefined },
      ],
      true
    );

    expect(screen.getByText("Phone · iPhone 17 Pro")).toBeInTheDocument();
    expect(screen.getByText("Phone")).toBeInTheDocument();
  });
});

describe("AccountDevicesSection rename", () => {
  it("lets a device trusted for admin rename every device, including this device", async () => {
    const user = userEvent.setup();
    const { onRequestRename } = renderSection(ACCOUNT_DEVICES, true);

    expect(screen.getAllByRole("button", { name: "Rename" })).toHaveLength(ACCOUNT_DEVICES.length);
    for (const device of ACCOUNT_DEVICES) {
      expect(renameButtonFor(device.id)).toBeEnabled();
    }

    const other = ACCOUNT_DEVICES.find(device => !device.thisDevice)!;
    await user.click(renameButtonFor(other.id));
    expect(onRequestRename).toHaveBeenCalledExactlyOnceWith(other);
  });

  it("lets a device not trusted for admin rename only itself", async () => {
    const user = userEvent.setup();
    const { onRequestRename } = renderSection(ACCOUNT_NON_ADMIN_DEVICES, false);

    const self = ACCOUNT_NON_ADMIN_DEVICES.find(device => device.thisDevice)!;
    expect(renameButtonFor(self.id)).toBeEnabled();
    for (const device of ACCOUNT_NON_ADMIN_DEVICES.filter(item => !item.thisDevice)) {
      const button = renameButtonFor(device.id);
      expect(button).toBeDisabled();
      expect(button).toHaveAttribute("title", "Only a device trusted for admin can do this.");
    }

    await user.click(renameButtonFor(self.id));
    expect(onRequestRename).toHaveBeenCalledExactlyOnceWith(self);
  });
});
