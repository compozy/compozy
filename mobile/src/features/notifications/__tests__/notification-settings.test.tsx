import { fireEvent, render, screen } from "@testing-library/react-native";

import { ComputerApiError } from "@/data/api-error";
import { ComputerReminders } from "../computer-reminders";
import { createComputerCalls } from "@/data/computer-calls";
import { createReminderSettings } from "@/data/reminder-settings";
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
    expect(toggle("Agent notices")).toHaveProp("value", false);

    await fireEvent(toggle("Finished"), "valueChange", true);
    await fireEvent(toggle("Agent notices"), "valueChange", true);
    await fireEvent(toggle(COMPUTER_SWITCH), "valueChange", false);
    expect(notifications.prefs()).toEqual({
      needsYou: true,
      finished: true,
      notices: true,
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
    expect(toggle("Agent notices")).toBeDisabled();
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
    expect(notificationSummary("granted", { ...none, notices: true }, "en")).toBe("Agent notices");
    expect(notificationSummary("denied", both, "en")).toBe("Off");
    expect(notificationSummary("granted", both, "pt-BR")).toBe("Precisa de você, Turno concluído");
    expect(notificationSummary("granted", { ...none, notices: true }, "pt-BR")).toBe(
      "Avisos dos agentes"
    );
    expect(notificationSummary("denied", both, "pt-BR")).toBe("Desativadas");
  });
});

describe("computer reminders [UT-029]", () => {
  const label = "Remind me on " + online.computer.name;
  const save = "Save quiet hours";
  it.each([403, 404, 405])(
    "Should hide cached reminders when an older computer returns %i",
    async status => {
      const read = jest.fn(async () => {
        throw new ComputerApiError({ status });
      });
      await render(
        <ComputerReminders
          api={{
            cached: () => ({ pushEnabled: true, delays: ["15m"], quietHours: "" }),
            read,
            update: jest.fn(),
            remember: jest.fn(),
          }}
          computer={{ ...online.computer, connected: true }}
        />
      );
      expect(read).toHaveBeenCalledWith(online.computer.id);
      expect(screen.queryByRole("switch", { name: label })).toBeNull();
      expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
    }
  );
  async function setup({ offline = false, push = true, refuse = false, failRefresh = false } = {}) {
    const computer = offline
      ? { computer: { ...online.computer, online: false }, connection: { state: "idle" as const } }
      : online;
    const source = createFixtureDataSource({ latencyMs: 0, computers: [computer] });
    const requests: { id: string; path: string; method: string; body: unknown }[] = [];
    let config = { reminder_delays: ["25m"], quiet_hours: "21:00-07:00", push_enabled: push };
    const calls = createComputerCalls(id => async (path, init) => {
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      requests.push({ id, path: String(path), body, method: init?.method ?? "GET" });
      if (init?.method === "PATCH") {
        if (refuse) throw new Error("conflict");
        config = { ...config, ...body.config };
        return {
          ok: true,
          json: async () => ({ applied: true, revision: "rev" + requests.length }),
        } as Response;
      }
      if (failRefresh && requests.length === 3) throw new Error("offline");
      return {
        ok: true,
        json: async () => ({ config, revision: "rev" + requests.length }),
      } as Response;
    });
    const reminders = createReminderSettings(calls, source.storage);
    if (offline)
      reminders.remember(online.computer.id, {
        pushEnabled: true,
        delays: ["15m"],
        quietHours: "23:00-06:00",
      });
    await render(
      <DataSourceProvider
        value={{
          ...source,
          reminders,
          notifications: createFixtureNotifications({ permission: "granted" }),
        }}
      >
        <Settings />
      </DataSourceProvider>
    );
    await screen.findByRole("switch", { name: label });
    return { requests, reminders };
  }
  it("Should send each change to the computer with its current revision", async () => {
    const { requests, reminders } = await setup();
    expect(screen.getByText("Applies to all phones of this computer")).toBeOnTheScreen();
    expect(screen.getByLabelText("Start")).toHaveProp("value", "21:00");
    expect(screen.getByLabelText("End")).toHaveProp("value", "07:00");
    await fireEvent.changeText(screen.getByLabelText("Start"), "2400");
    expect(screen.getByRole("button", { name: save })).toBeDisabled();
    await fireEvent.changeText(screen.getByLabelText("Start"), "0700");
    expect(screen.getByRole("button", { name: save })).toBeDisabled();
    await fireEvent.changeText(screen.getByLabelText("Start"), "2230");
    await fireEvent.changeText(screen.getByLabelText("End"), "0815");
    await fireEvent.press(screen.getByRole("button", { name: save }));
    await fireEvent(toggle(label), "valueChange", false);
    expect(toggle(label)).toHaveProp("value", false);
    await fireEvent(toggle(label), "valueChange", true);
    await fireEvent(toggle("Quiet hours for " + online.computer.name), "valueChange", false);
    expect(screen.queryByLabelText("End")).toBeNull();
    const target = { id: online.computer.id, path: "/api/settings/always-on", method: "PATCH" };
    const read = { ...target, method: "GET", body: undefined };
    expect(requests).toEqual([
      read,
      { ...target, body: { expected_revision: "rev1", config: { quiet_hours: "22:30-08:15" } } },
      read,
      { ...target, body: { expected_revision: "rev3", config: { reminder_delays: [] } } },
      read,
      { ...target, body: { expected_revision: "rev5", config: { reminder_delays: ["25m"] } } },
      read,
      { ...target, body: { expected_revision: "rev7", config: { quiet_hours: "" } } },
      read,
    ]);
    expect(reminders.cached(online.computer.id)?.revision).toBe("rev9");
    expect(reminders.cached(online.computer.id)?.quietHours).toBe("");
    expect(reminders.cached("other")).toBeNull();
  });
  it("Should keep computer settings available when this phone mutes its notifications", async () => {
    await setup();
    await fireEvent(toggle(COMPUTER_SWITCH), "valueChange", false);
    expect(toggle(COMPUTER_SWITCH)).toHaveProp("value", false);
    expect(toggle(label)).toBeEnabled();
    expect(screen.getByLabelText("Start")).toBeEnabled();
  });
  it("Should restore the last custom quiet hours after the switch returns to on", async () => {
    const { reminders } = await setup();
    const quiet = "Quiet hours for " + online.computer.name;
    await fireEvent(toggle(quiet), "valueChange", false);
    await fireEvent(toggle(quiet), "valueChange", true);
    expect(reminders.cached(online.computer.id)?.quietHours).toBe("21:00-07:00");
    expect(screen.getByLabelText("Start")).toHaveProp("value", "21:00");
    expect(screen.getByLabelText("End")).toHaveProp("value", "07:00");
  });
  it("Should preserve an unsaved range through a failed save and a refresh", async () => {
    await setup({ refuse: true });
    await fireEvent.changeText(screen.getByLabelText("Start"), "2345");
    await fireEvent.press(screen.getByRole("button", { name: save }));
    expect(screen.getByLabelText("Start")).toHaveProp("value", "23:45");
    await fireEvent.press(screen.getByRole("button", { name: "Try again" }));
    expect(screen.getByLabelText("Start")).toHaveProp("value", "23:45");
    expect(screen.getByRole("button", { name: save })).toBeEnabled();
  });
  it("Should retry only the read when the computer accepts a change but the next read fails", async () => {
    const { requests, reminders } = await setup({ failRefresh: true });
    await fireEvent(toggle(label), "valueChange", false);
    expect(toggle(label)).toBeDisabled();
    expect(reminders.cached(online.computer.id)?.delays).toEqual(["25m"]);
    await fireEvent.press(screen.getByRole("button", { name: "Try again" }));
    expect(toggle(label)).toHaveProp("value", false);
    expect(reminders.cached(online.computer.id)?.delays).toEqual([]);
    expect(requests.map(request => request.method)).toEqual(["GET", "PATCH", "GET", "GET"]);
  });
  it("Should show the last values without connecting to an offline computer", async () => {
    const { requests } = await setup({ offline: true });
    expect(toggle(label)).toBeDisabled();
    expect(screen.getByLabelText("Start")).toHaveProp("value", "23:00");
    expect(screen.getByLabelText("End")).toBeDisabled();
    expect(requests).toHaveLength(0);
  });
  it("Should keep the schedule read-only when the computer disables push", async () => {
    const { requests } = await setup({ push: false });
    expect(screen.getByText("Push notifications are off on this computer.")).toBeOnTheScreen();
    expect(toggle(label)).toBeDisabled();
    expect(screen.getByLabelText("Start")).toBeDisabled();
    expect(requests).toHaveLength(1);
  });
  it("Should keep the confirmed schedule and read the computer again after a conflict", async () => {
    const { requests } = await setup({ refuse: true });
    await fireEvent(toggle(label), "valueChange", false);
    expect(toggle(label)).toHaveProp("value", true);
    expect(toggle(label)).toBeDisabled();
    await fireEvent.press(screen.getByRole("button", { name: "Try again" }));
    expect(toggle(label)).toBeEnabled();
    expect(requests).toHaveLength(3);
  });
});
