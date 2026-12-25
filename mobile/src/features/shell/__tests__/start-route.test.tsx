import { act, fireEvent, render, renderHook, screen } from "@testing-library/react-native";
import { router, Slot, Stack, type Href } from "expo-router";
import { renderRouter } from "expo-router/testing-library";
import { useSyncExternalStore } from "react";
import { AppState, Text, type AppStateStatus, type NativeEventSubscription } from "react-native";

import { unstable_settings as tabsSettings } from "@/app/(tabs)/_layout";
import { fixtureProducts } from "@/data/account-fixtures";
import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { fixtureFreeSession, fixtureSession } from "@/data/fixtures";
import type { SessionState } from "@/features/auth/session-context";
import { PaywallView } from "@/features/billing/paywall-view";
import { diagnosticsText } from "@/features/diagnostics/last-error";

import { RootStack } from "../root-stack";
import { ScreenError } from "../screen-error";
import { startRoute } from "../start-route";
import { needsYouBadge, visibleTabs } from "../tabs";
import { useSheetClose } from "../use-sheet-close";
import { useShownOnce } from "../use-shown-once";

describe("app start", () => {
  it("Should open the paywall at each launch of a Free account (UT-042)", () => {
    expect(startRoute({ status: "signed_in", session: fixtureFreeSession })).toBe("/paywall");
    expect(startRoute({ status: "signed_in", session: fixtureFreeSession, restored: true })).toBe(
      "/paywall"
    );
  });

  it("Should let a Free account open Account without a purchase (UT-042)", async () => {
    const onAccount = jest.fn();
    const onSubscribe = jest.fn();
    await render(
      <PaywallView
        state={{
          view: "plans",
          plans: { status: "ready", products: fixtureProducts },
          busy: null,
          notice: null,
        }}
        onSubscribe={onSubscribe}
        onRestore={jest.fn()}
        onReloadPlans={jest.fn()}
        onCheckAgain={jest.fn()}
        onSeePlans={jest.fn()}
        onContinue={jest.fn()}
        onAccount={onAccount}
        onSupport={jest.fn()}
      />
    );
    await fireEvent.press(screen.getByRole("button", { name: "Account" }));
    expect(onAccount).toHaveBeenCalledTimes(1);
    expect(onSubscribe).not.toHaveBeenCalled();
  });

  it("Should route the other session states", () => {
    expect(startRoute({ status: "loading" })).toBeNull();
    expect(startRoute({ status: "signed_out" })).toBe("/sign-in");
    expect(startRoute({ status: "signed_in", session: fixtureSession })).toBe("/computers");
  });

  // iOS starts the app for a push that removes a notification.
  it("Should wait for the first time on the screen after a start in the background", async () => {
    const listeners = new Set<(state: AppStateStatus) => void>();
    const listen = jest
      .spyOn(AppState, "addEventListener")
      .mockImplementation((_event, listener) => {
        listeners.add(listener);
        return { remove: () => listeners.delete(listener) } as unknown as NativeEventSubscription;
      });
    const state = jest.replaceProperty(AppState, "currentState", "background");
    const moveTo = (next: AppStateStatus) =>
      act(async () => {
        state.replaceValue(next);
        for (const listener of listeners) listener(next);
      });
    const { result } = await renderHook(useShownOnce);
    expect(result.current).toBe(false);

    await moveTo("active");
    expect(result.current).toBe(true);
    await moveTo("background");
    expect(result.current).toBe(true);

    state.restore();
    listen.mockRestore();
  });
});

/**
 * The real guards of the app, with screens that draw nothing. `index` does not redirect here.
 * `purchaseOpen` keeps the paywall open while it shows the result of a purchase.
 */
async function renderGuards(first: SessionState, initialUrl: string, purchaseOpen = false) {
  let state = { session: first, purchaseOpen };
  const listeners = new Set<() => void>();
  const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => listeners.delete(listener);
  };
  function Layout() {
    const { session, purchaseOpen: held } = useSyncExternalStore(subscribe, () => state);
    const appOpen = session.status === "signed_in" && session.session.plan === "pro" && !held;
    return <RootStack state={session} appOpen={appOpen} />;
  }
  const empty = () => null;
  const index = jest.fn(empty);
  const app = await renderRouter(
    {
      _layout: Layout,
      index,
      "sign-in": empty,
      paywall: empty,
      language: empty,
      "(tabs)/_layout": { default: () => <Slot />, unstable_settings: tabsSettings },
      "(tabs)/sessions": empty,
      "(tabs)/computers": empty,
      "allow-notifications": empty,
      session: empty,
      "session-details": empty,
      "session-changes": empty,
      "new-session": empty,
      "session-runtime": empty,
      "session-actions": empty,
      "session-rename": empty,
      "session-later": empty,
      "session-labels": empty,
      account: empty,
      "delete-account": empty,
    },
    { initialUrl }
  );
  return {
    app,
    index,
    change: (next: SessionState) =>
      act(async () => {
        state = { session: next, purchaseOpen: false };
        for (const listener of listeners) listener();
      }),
  };
}

const pro: SessionState = { status: "signed_in", session: fixtureSession };
const free: SessionState = { status: "signed_in", session: fixtureFreeSession };

describe("entry to the app from an open screen", () => {
  // `renderRouter` starts the fake timers.
  afterEach(() => jest.useRealTimers());

  // On Android the empty `index` stayed on the screen after "You have Pro".
  it.each<[string, SessionState, boolean, string, SessionState, string]>([
    ["the user closes the purchase result", pro, true, "/paywall", pro, "/computers"],
    ["another device buys Pro", free, false, "/paywall", pro, "/computers"],
    ["a Pro account signs in", { status: "signed_out" }, false, "/sign-in", pro, "/computers"],
    ["a Free account signs in", { status: "signed_out" }, false, "/sign-in", free, "/paywall"],
  ])("Should open the next screen without index when %s", async (...row) => {
    const [, first, purchaseOpen, start, next, expected] = row;
    const { app, index, change } = await renderGuards(first, start, purchaseOpen);
    expect(app.getPathname()).toBe(start);

    await change(next);

    expect(app.getPathname()).toBe(expected);
    expect(router.canGoBack()).toBe(false);
    expect(index).not.toHaveBeenCalled();
  });
});

describe("loss of access to the open screen", () => {
  // `renderRouter` starts the fake timers.
  afterEach(() => jest.useRealTimers());

  // `index` draws nothing, and iOS can keep it on the screen when a sheet closes at the same time.
  it.each<[string, SessionState, string, string | null, SessionState, string]>([
    [
      "a sign-out from the account sheet",
      pro,
      "/computers",
      "/account",
      { status: "signed_out", reason: "user" },
      "/sign-in",
    ],
    [
      "a sign-out from the account sheet above the paywall",
      free,
      "/paywall",
      "/account",
      { status: "signed_out", reason: "user" },
      "/sign-in",
    ],
    [
      "a revocation with a session sheet open",
      pro,
      "/computers",
      "/session-actions",
      { status: "signed_out", reason: "revoked" },
      "/sign-in",
    ],
    [
      "a revocation with no sheet open",
      pro,
      "/computers",
      null,
      { status: "signed_out", reason: "revoked" },
      "/sign-in",
    ],
    [
      "a deletion of the account",
      pro,
      "/computers",
      "/delete-account",
      { status: "signed_out", reason: "deleted" },
      "/sign-in",
    ],
    [
      "the end of the Pro plan with a session sheet open",
      pro,
      "/computers",
      "/session-actions",
      free,
      "/paywall",
    ],
    ["the end of the Pro plan with no sheet open", pro, "/computers", null, free, "/paywall"],
  ])("Should replace the whole stack without index after %s", async (...row) => {
    const [, first, start, open, next, expected] = row;
    const { app, index, change } = await renderGuards(first, start);
    if (open) await act(async () => router.push(open as Href));
    expect(app.getPathname()).toBe(open ?? start);

    await change(next);

    expect(app.getPathname()).toBe(expected);
    expect(router.canGoBack()).toBe(false);
    expect(index).not.toHaveBeenCalled();
  });
});

describe("a screen that cannot draw", () => {
  // React writes each caught error to the console.
  beforeEach(() => {
    jest.spyOn(console, "error").mockImplementation(() => undefined);
  });
  // `renderRouter` starts the fake timers.
  afterEach(() => {
    jest.restoreAllMocks();
    jest.useRealTimers();
  });

  /** A tab and a session above the tabs. Each one draws only while `broken` does not name it. */
  async function renderScreens(broken: Set<string>) {
    const source = createFixtureDataSource();
    const screenOf = (name: string) =>
      function Screen() {
        if (broken.has(name)) throw new TypeError("Cannot read property 'map' of undefined");
        return <Text>{`The ${name} screen`}</Text>;
      };
    const app = await renderRouter(
      {
        _layout: {
          default: () => (
            <DataSourceProvider value={source}>
              <Stack screenOptions={{ headerShown: false }} />
            </DataSourceProvider>
          ),
          unstable_settings: { screenErrorBoundary: ScreenError },
        },
        "(tabs)/_layout": () => (
          <>
            <Slot />
            <Text>Tab bar</Text>
          </>
        ),
        "(tabs)/computers": screenOf("computers"),
        session: screenOf("session"),
      },
      { initialUrl: "/computers" }
    );
    return { app, storage: source.storage };
  }

  it("Should keep the tab bar, keep the error for support, and draw again", async () => {
    const broken = new Set(["computers"]);
    const { storage } = await renderScreens(broken);

    expect(screen.getByText("Something went wrong")).toBeOnTheScreen();
    expect(screen.getByText("Tab bar")).toBeOnTheScreen();
    expect(diagnosticsText(storage)).toContain("Cannot read property 'map' of undefined");

    broken.clear();
    await fireEvent.press(screen.getByRole("button", { name: "Try again" }));
    expect(screen.getByText("The computers screen")).toBeOnTheScreen();
  });

  it("Should let the user leave for the screen below", async () => {
    const { app } = await renderScreens(new Set(["session"]));
    await act(async () => router.push("/session" as Href));
    expect(screen.getByText("Something went wrong")).toBeOnTheScreen();

    await fireEvent.press(screen.getByRole("button", { name: "Back" }));

    expect(app.getPathname()).toBe("/computers");
    expect(screen.getByText("The computers screen")).toBeOnTheScreen();
  });
});

describe("a sheet whose request ends late", () => {
  // `renderRouter` starts the fake timers.
  afterEach(() => jest.useRealTimers());

  /** A sheet over an open session. It closes when its request ends. */
  async function renderSheet() {
    let end = () => {};
    const request = new Promise<void>(resolve => {
      end = resolve;
    });
    function Sheet() {
      const { close } = useSheetClose();
      return <Text onPress={() => void request.then(close)}>Save</Text>;
    }
    const empty = () => null;
    const app = await renderRouter(
      {
        _layout: () => <Stack screenOptions={{ headerShown: false }} />,
        index: empty,
        session: empty,
        "session-changes": empty,
        "session-rename": Sheet,
      },
      { initialUrl: "/" }
    );
    await act(async () => router.push("/session" as Href));
    await act(async () => router.push("/session-rename" as Href));
    await fireEvent.press(screen.getByText("Save"));
    return { app, endRequest: () => act(async () => end()) };
  }

  it("Should close the sheet when it is still open", async () => {
    const { app, endRequest } = await renderSheet();
    await endRequest();
    expect(app.getPathname()).toBe("/session");
  });

  it("Should keep the screen below when the user closed the sheet", async () => {
    const { app, endRequest } = await renderSheet();
    await act(async () => router.back());
    await endRequest();
    expect(app.getPathname()).toBe("/session");
  });

  it("Should keep a screen that opened over the sheet", async () => {
    const { app, endRequest } = await renderSheet();
    await act(async () => router.push("/session-changes" as Href));
    await endRequest();
    expect(app.getPathname()).toBe("/session-changes");
  });
});

describe("tab bar", () => {
  it("Should show Needs you only when its feature is on", () => {
    const names = (needsYou: boolean) => visibleTabs({ needsYou }, "en").map(tab => tab.name);
    expect(names(false)).toEqual(["sessions", "computers", "settings"]);
    expect(names(true)).toEqual(["sessions", "needs-you", "computers", "settings"]);
  });

  it("Should hide the badge at 0 and limit it to 99+", () => {
    expect([0, 1, 99, 100].map(needsYouBadge)).toEqual([undefined, "1", "99", "99+"]);
  });
});
