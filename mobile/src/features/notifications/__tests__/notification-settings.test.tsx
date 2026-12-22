import { fireEvent, render, screen } from "@testing-library/react-native";

import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { createFixtureNotifications } from "@/data/fixture-notifications";
import { fixtureComputersByStatus } from "@/data/fixtures";
import {
  DEFAULT_NOTIFICATION_PREFS,
  type NotificationPermission,
  type NotificationsApi,
} from "@/data/notifications";

import { notificationSummary } from "../notification-prefs";
import { NotificationSettingsView } from "../notification-settings-view";
import { useNotificationSettings } from "../use-notification-settings";

const { online } = fixtureComputersByStatus;
const COMPUTER_SWITCH = `Notifications from ${online.computer.name}`;

function Settings() {
  return <NotificationSettingsView {...useNotificationSettings()} />;
}

async function renderSettings(
  permission: NotificationPermission,
  overrides: Partial<NotificationsApi> = {}
) {
  const notifications = { ...createFixtureNotifications({ permission }), ...overrides };
  const source = createFixtureDataSource({ latencyMs: 0, computers: [online] });
  await render(
    <DataSourceProvider value={{ ...source, notifications }}>
      <Settings />
    </DataSourceProvider>
  );
  await screen.findByRole("switch", { name: COMPUTER_SWITCH });
  return notifications;
}

const toggle = (name: string) => screen.getByRole("switch", { name });

describe("Settings → Notifications (US-021)", () => {
  it("Should save each kind and each computer", async () => {
    const notifications = await renderSettings("granted");
    expect(toggle("Needs you")).toHaveProp("value", true);
    expect(toggle("Finished")).toHaveProp("value", false);

    await fireEvent(toggle("Finished"), "valueChange", true);
    await fireEvent(toggle(COMPUTER_SWITCH), "valueChange", false);
    expect(notifications.prefs()).toEqual({
      needsYou: true,
      finished: true,
      mutedComputers: [online.computer.id],
    });
  });

  it("Should move the switch back when the cloud does not take the change", async () => {
    await renderSettings("granted", {
      setPrefs: async () => {
        throw new Error("offline");
      },
    });
    await fireEvent(toggle("Finished"), "valueChange", true);
    expect(await screen.findByText(/^Couldn't save the change\./)).toBeOnTheScreen();
    expect(toggle("Finished")).toHaveProp("value", false);
  });

  it("Should open the phone settings when the system blocks notifications (US-021.EC-1)", async () => {
    const openSystemSettings = jest.fn();
    await renderSettings("denied", { openSystemSettings });
    expect(toggle("Needs you")).toBeDisabled();
    await fireEvent.press(screen.getByRole("button", { name: "Open Settings" }));
    expect(openSystemSettings).toHaveBeenCalledTimes(1);
  });

  it("Should turn the switches on after the user allows notifications", async () => {
    await renderSettings("undetermined");
    await fireEvent.press(screen.getByRole("button", { name: "Turn on notifications" }));
    expect(toggle("Needs you")).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Turn on notifications" })).toBeNull();
  });
});

describe("notification summary of Settings", () => {
  it("Should name the kinds that arrive, and say Off without the permission", () => {
    const both = { ...DEFAULT_NOTIFICATION_PREFS, needsYou: true, finished: true };
    const none = { ...both, needsYou: false, finished: false };
    expect(notificationSummary("granted", both, "en")).toBe("Needs you, Finished");
    expect(notificationSummary("granted", { ...both, finished: false }, "en")).toBe("Needs you");
    expect(notificationSummary("granted", none, "en")).toBe("Off");
    expect(notificationSummary("denied", both, "en")).toBe("Off");
    expect(notificationSummary("granted", both, "pt-BR")).toBe("Precisa de você, Turno concluído");
    expect(notificationSummary("denied", both, "pt-BR")).toBe("Desativadas");
  });
});
