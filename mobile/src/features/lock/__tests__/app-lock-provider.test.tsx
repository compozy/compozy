import { act, fireEvent, render, screen } from "@testing-library/react-native";
import {
  AppState,
  BackHandler,
  Platform,
  Text,
  type AppStateStatus,
  type NativeEventSubscription,
} from "react-native";

import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import type { BiometricCapability, BiometricResult } from "@/data/types";

import { AppLockProvider, ContentModal } from "../app-lock-provider";

const LOCKED = "CompozyOS is locked";
const listeners = new Set<(status: AppStateStatus) => void>();
let now = Date.parse("2026-12-21T15:00:00Z");

const moveTo = (status: AppStateStatus) =>
  act(async () => {
    for (const listener of listeners) listener(status);
  });

async function leaveFor(minutes: number) {
  await moveTo("background");
  now += minutes * 60_000;
  await moveTo("active");
}

/** Renders the lock around the app. The system check returns `results` in order, then a cancel. */
async function renderLock(capability: BiometricCapability, ...results: BiometricResult[]) {
  const authenticate = jest.fn(
    async (): Promise<BiometricResult> => results.shift() ?? "cancelled"
  );
  const biometrics = { capability: async () => capability, authenticate };
  await render(
    <DataSourceProvider value={{ ...createFixtureDataSource(), biometrics }}>
      <AppLockProvider active>
        <Text>Sessions</Text>
        <ContentModal>
          <Text>Photo</Text>
        </ContentModal>
      </AppLockProvider>
    </DataSourceProvider>
  );
  return authenticate;
}

beforeEach(() => {
  listeners.clear();
  jest.spyOn(Date, "now").mockImplementation(() => now);
  jest.spyOn(AppState, "addEventListener").mockImplementation((_event, listener) => {
    listeners.add(listener);
    return { remove: () => listeners.delete(listener) } as unknown as NativeEventSubscription;
  });
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe("AppLockProvider", () => {
  it("Should lock a restored session at launch until the check passes", async () => {
    const authenticate = await renderLock("biometric", "cancelled", "success");
    expect(await screen.findByText(LOCKED)).toBeOnTheScreen();
    expect(authenticate).toHaveBeenCalledTimes(1);

    await fireEvent.press(screen.getByRole("button", { name: "Unlock" }));
    expect(screen.queryByText(LOCKED)).toBeNull();
  });

  it("Should wait for the foreground when a push starts the app in the background", async () => {
    const state = jest.replaceProperty(AppState, "currentState", "background");
    const authenticate = await renderLock("biometric", "success");
    expect(await screen.findByText(LOCKED)).toBeOnTheScreen();
    expect(authenticate).not.toHaveBeenCalled();

    state.replaceValue("active");
    await moveTo("active");
    expect(authenticate).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(LOCKED)).toBeNull();
  });

  it("Should ask again after 5 minutes away, and not before", async () => {
    const authenticate = await renderLock("biometric", "success", "cancelled");
    expect(screen.queryByText(LOCKED)).toBeNull();

    await leaveFor(4);
    expect(screen.queryByText(LOCKED)).toBeNull();
    expect(authenticate).toHaveBeenCalledTimes(1);

    await leaveFor(5);
    expect(await screen.findByText(LOCKED)).toBeOnTheScreen();
    expect(authenticate).toHaveBeenCalledTimes(2);
  });

  it("Should hide a modal on Android while the cover or the lock screen shows", async () => {
    jest.replaceProperty(Platform, "OS", "android");
    await renderLock("biometric", "success", "cancelled", "success");
    expect(screen.getByText("Photo")).toBeOnTheScreen();

    await moveTo("background");
    expect(screen.queryByText("Photo")).toBeNull();
    now += 5 * 60_000;
    await moveTo("active");
    expect(await screen.findByText(LOCKED)).toBeOnTheScreen();
    expect(screen.queryByText("Photo")).toBeNull();

    await fireEvent.press(screen.getByRole("button", { name: "Unlock" }));
    expect(screen.getByText("Photo")).toBeOnTheScreen();
  });

  it("Should keep a screen reader and Back away from the locked session on Android", async () => {
    jest.replaceProperty(Platform, "OS", "android");
    const remove = jest.fn();
    const listen = jest.spyOn(BackHandler, "addEventListener").mockReturnValue({ remove });
    const leave = jest.spyOn(BackHandler, "exitApp").mockImplementation(() => undefined);
    await renderLock("biometric", "cancelled", "success");
    expect(await screen.findByText(LOCKED)).toBeOnTheScreen();

    // A query skips what a screen reader cannot reach. The session stays in place below the lock.
    expect(screen.queryByText("Sessions")).toBeNull();
    expect(screen.getByText("Sessions", { includeHiddenElements: true })).toBeOnTheScreen();
    const goBack = listen.mock.lastCall?.[1];
    expect(goBack?.({ type: "hardwareBackPress", timeStamp: 0 })).toBe(true);
    expect(leave).toHaveBeenCalledTimes(1);

    await fireEvent.press(screen.getByRole("button", { name: "Unlock" }));
    expect(screen.getByText("Sessions")).toBeOnTheScreen();
    expect(remove).toHaveBeenCalledTimes(listen.mock.calls.length);
  });

  it("Should offer the passcode after 3 failed attempts", async () => {
    const authenticate = await renderLock("biometric", "failed", "failed", "failed", "success");
    await fireEvent.press(await screen.findByRole("button", { name: "Try again" }));
    await fireEvent.press(await screen.findByRole("button", { name: "Try again" }));
    await fireEvent.press(await screen.findByRole("button", { name: "Use passcode" }));

    expect(authenticate).toHaveBeenLastCalledWith("Unlock CompozyOS", { allowPasscode: true });
    expect(screen.queryByText(LOCKED)).toBeNull();
  });

  it("Should ask for the passcode at every lock on a phone without biometrics", async () => {
    const authenticate = await renderLock("passcode", "success", "success");
    await leaveFor(5);

    expect(authenticate.mock.calls).toEqual([
      ["Unlock CompozyOS", { allowPasscode: true }],
      ["Unlock CompozyOS", { allowPasscode: true }],
    ]);
    expect(screen.queryByText(LOCKED)).toBeNull();
  });
});
