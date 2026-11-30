// Suite: Settings → Account → Devices rename action
// Invariant: Every device row, including This device, shows Rename. A device trusted for admin
//            may rename any device; any other device may rename only itself, and other rows
//            keep Rename disabled behind the admin-only title.
// Boundary IN: AccountDevicesSection.
// Boundary OUT: Rename dialog validation (settings-rename-dialog suite) and the PATCH mutation
//               (use-account-device-mutations suite).

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { ACCOUNT_DEVICES } from "@/systems/computers/mocks/remote-computers-fixtures";
import { ACCOUNT_NON_ADMIN_DEVICES } from "@/systems/computers/mocks/remote-computers-fixtures-lane-a";
import type { AccountDeviceFixture } from "@/systems/computers/mocks/remote-computers-types";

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
