import { act, render } from "@testing-library/react-native";

import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { createFixtureNotifications } from "@/data/fixture-notifications";
import { fixtureSession } from "@/data/fixtures";
import type { NotificationsApi, NotificationTarget } from "@/data/notifications";
import type { ComputerSnapshot } from "@/data/types";
import { SessionProvider, type SessionState } from "@/features/auth/session-context";

import { NotificationCoordinator } from "../notification-coordinator";

const mockNavigate = jest.fn();
const mockDismissTo = jest.fn();
const mockRouter = { navigate: mockNavigate, dismissTo: mockDismissTo };
/** `tabs: false`: a sheet or a transcript covers the tabs. */
let mockRoute: { pathname: string; params: Record<string, string>; tabs?: boolean };
let mockContentVisible: boolean;

jest.mock("expo-router", () => ({
  useRouter: () => mockRouter,
  usePathname: () => mockRoute.pathname,
  useGlobalSearchParams: () => mockRoute.params,
  useSegments: () => (mockRoute.tabs === false ? [] : ["(tabs)"]),
}));
jest.mock("@/features/lock/app-lock-provider", () => ({
  useAppLock: () => ({ contentVisible: mockContentVisible }),
}));

const SIGNED_IN: SessionState = { status: "signed_in", session: fixtureSession };
const CARD: NotificationTarget = {
  kind: "needs_you",
  computerId: "cmp_1",
  workspaceId: "ws_1",
  sessionId: "sess-1",
  requestId: "int-1",
};
const CARD_ROUTE = {
  pathname: "/needs-you/request",
  params: { computer: "cmp_1", workspace: "ws_1", session: "sess-1", request: "int-1" },
};

function createOpens(first: NotificationTarget | null = null) {
  let pending = first;
  const listeners = new Set<() => void>();
  const emit = () => listeners.forEach(listener => listener());
  return {
    subscribe: (listener: () => void) => {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    hasPending: () => pending !== null,
    take: () => {
      const target = pending;
      pending = null;
      emit();
      return target;
    },
    tap: (target: NotificationTarget) => {
      pending = target;
      emit();
    },
  };
}

interface Options {
  session?: SessionState;
  notifications?: Partial<NotificationsApi>;
  computers?: ComputerSnapshot[];
}

async function renderCoordinator({ session = SIGNED_IN, notifications, computers }: Options = {}) {
  const source = {
    ...createFixtureDataSource({ latencyMs: 0, computers }),
    // Allowed, so the offer does not open in the tests of a tap.
    notifications: { ...createFixtureNotifications({ permission: "granted" }), ...notifications },
  };
  // A new element for each render, so a change of the mocked hooks reaches the coordinator.
  const tree = () => (
    <DataSourceProvider value={source}>
      <SessionProvider initial={session}>
        <NotificationCoordinator />
      </SessionProvider>
    </DataSourceProvider>
  );
  const view = await render(tree());
  const settle = () => act(async () => void (await jest.advanceTimersByTimeAsync(10)));
  await settle();
  return {
    settle,
    update: async () => {
      await view.rerender(tree());
      await settle();
    },
    unmount: () => view.unmount(),
  };
}

beforeEach(() => {
  jest.useFakeTimers();
  mockNavigate.mockClear();
  mockDismissTo.mockClear();
  mockRoute = { pathname: "/sessions", params: {} };
  mockContentVisible = true;
});

afterEach(() => {
  jest.useRealTimers();
});

describe("a tap on a notification", () => {
  it("Should open the exact card of a cold start only after the app lock and the start screen", async () => {
    mockRoute = { pathname: "/", params: {}, tabs: false };
    mockContentVisible = false;
    const { update } = await renderCoordinator({ notifications: { opens: createOpens(CARD) } });
    mockRoute = { pathname: "/sessions", params: {} };
    await update();
    expect(mockNavigate).not.toHaveBeenCalled();

    mockContentVisible = true;
    await update();
    expect(mockNavigate.mock.calls).toEqual([[CARD_ROUTE, { withAnchor: true }]]);
  });

  it("Should open the transcript of a finished turn while the app is open", async () => {
    const opens = createOpens();
    const { settle } = await renderCoordinator({ notifications: { opens } });
    opens.tap({
      kind: "finished",
      computerId: "cmp_1",
      workspaceId: "ws_1",
      sessionId: "sess-1",
    });
    await settle();
    expect(mockNavigate.mock.calls).toEqual([
      [
        {
          pathname: "/session",
          params: { computer: "cmp_1", workspace: "ws_1", session: "sess-1" },
        },
        { withAnchor: true },
      ],
    ]);
  });

  it("Should close the screen that covers the tabs before it opens the card", async () => {
    mockRoute = { pathname: "/account", params: {}, tabs: false };
    await renderCoordinator({ notifications: { opens: createOpens(CARD) } });
    expect(mockDismissTo.mock.calls).toEqual([[CARD_ROUTE, { withAnchor: true }]]);
    expect(mockNavigate).not.toHaveBeenCalled();
  });

  it.each<[NotificationTarget["kind"] & `${string}_list`, string]>([
    ["needs_you_list", "/needs-you"],
    ["finished_list", "/sessions"],
  ])("Should go back to the list of a group: %s", async (kind, list) => {
    mockRoute = { pathname: "/needs-you/request", params: {} };
    await renderCoordinator({ notifications: { opens: createOpens({ kind }) } });
    expect(mockDismissTo.mock.calls).toEqual([[list, { withAnchor: true }]]);
    expect(mockNavigate).not.toHaveBeenCalled();
  });

  it("Should drop a tap when nobody is signed in", async () => {
    const opens = createOpens(CARD);
    await renderCoordinator({ session: { status: "signed_out" }, notifications: { opens } });
    expect(opens.hasPending()).toBe(false);
    expect(mockNavigate).not.toHaveBeenCalled();
  });
});

describe("the signed-in phone", () => {
  it("Should register while a Pro account is signed in", async () => {
    const stop = jest.fn();
    const start = jest.fn((_deviceId: string) => stop);
    const { unmount } = await renderCoordinator({ notifications: { start } });
    expect(start.mock.calls).toEqual([[fixtureSession.deviceId]]);
    await unmount();
    expect(stop).toHaveBeenCalledTimes(1);

    start.mockClear();
    const free = { ...fixtureSession, plan: "free" as const };
    await renderCoordinator({
      session: { status: "signed_in", session: free },
      notifications: { start },
    });
    expect(start).not.toHaveBeenCalled();
  });

  it("Should name the session on the screen, and clear it when the screen closes (US-020.AC-3)", async () => {
    mockRoute = { pathname: "/session", params: { computer: "cmp_1", session: "sess-1" } };
    const setVisibleSession = jest.fn();
    const { update } = await renderCoordinator({ notifications: { setVisibleSession } });
    expect(setVisibleSession).toHaveBeenLastCalledWith({
      computerId: "cmp_1",
      sessionId: "sess-1",
    });

    mockRoute = { pathname: "/sessions", params: {} };
    await update();
    expect(setVisibleSession).toHaveBeenLastCalledWith(null);
  });
});

describe("the offer to turn on notifications", () => {
  const unasked = () => createFixtureNotifications({ permission: "undetermined" });

  it("Should open once for an account with a computer", async () => {
    const { update } = await renderCoordinator({ notifications: unasked() });
    await update();
    expect(mockNavigate.mock.calls).toEqual([["/allow-notifications"]]);
  });

  it.each<[string, Options]>([
    ["an account without a computer", { notifications: unasked(), computers: [] }],
    ["a phone that made the offer", { notifications: { ...unasked(), promptSeen: () => true } }],
    [
      "a phone that refused",
      { notifications: createFixtureNotifications({ permission: "denied" }) },
    ],
  ])("Should not open for %s", async (_name, options) => {
    await renderCoordinator(options);
    expect(mockNavigate).not.toHaveBeenCalled();
  });
});
