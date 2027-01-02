import { act, render } from "@testing-library/react-native";
import { AppState, type AppStateStatus, type NativeEventSubscription } from "react-native";

import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { createFixtureNotifications } from "@/data/fixture-notifications";
import { fixtureSession } from "@/data/fixtures";
import type { NeedsYouApi, RequestRecord, RequestTarget } from "@/data/needs-you";
import type {
  DeliveredNotification,
  NotificationsApi,
  NotificationTarget,
} from "@/data/notifications";
import type { ComputerSnapshot } from "@/data/types";
import { SessionProvider, type SessionState } from "@/features/auth/session-context";
import { CredentialsProvider } from "@/features/credentials/credentials-context";
import { NeedsYouProvider } from "@/features/needs-you/needs-you-context";

import { DeliveredNotifications } from "../delivered-notifications";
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
const CARD = {
  kind: "needs_you",
  computerId: "cmp_1",
  workspaceId: "ws_1",
  sessionId: "sess-1",
  requestId: "int-1",
} satisfies NotificationTarget;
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

  it("Should keep one card when an operator taps another reminder for the same approval", async () => {
    const requestId = "apr_29";
    mockRoute = {
      pathname: CARD_ROUTE.pathname,
      params: { ...CARD_ROUTE.params, request: requestId },
    };
    const opens = createOpens({ ...CARD, requestId });
    const { settle } = await renderCoordinator({ notifications: { opens } });
    expect(opens.hasPending()).toBe(false);
    expect(mockNavigate).not.toHaveBeenCalled();
    expect(mockDismissTo).not.toHaveBeenCalled();
    opens.tap({ ...CARD, requestId: "apr_30" });
    await settle();
    expect(mockNavigate).toHaveBeenCalledWith(
      { ...CARD_ROUTE, params: { ...CARD_ROUTE.params, request: "apr_30" } },
      { withAnchor: true }
    );
  });

  it.each(["finished", "reminder", "notice"] as const)(
    "Should open the transcript of %s while the app is open",
    async kind => {
      const opens = createOpens();
      const { settle } = await renderCoordinator({ notifications: { opens } });
      opens.tap({
        kind,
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
    }
  );

  it("Should close the screen that covers the tabs before it opens the card", async () => {
    mockRoute = { pathname: "/account", params: {}, tabs: false };
    await renderCoordinator({ notifications: { opens: createOpens(CARD) } });
    expect(mockDismissTo.mock.calls).toEqual([[CARD_ROUTE, { withAnchor: true }]]);
    expect(mockNavigate).not.toHaveBeenCalled();
  });

  it.each<[NotificationTarget["kind"] & `${string}_list`, string]>([
    ["needs_you_list", "/needs-you"],
    ["finished_list", "/sessions"],
    ["notice_list", "/sessions"],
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

describe("the notifications that the system shows", () => {
  const PENDING: DeliveredNotification = { eventId: "evt_pending", target: CARD };
  const ANSWERED: DeliveredNotification = {
    eventId: "evt_answered",
    target: { ...CARD, sessionId: "sess-2", requestId: "int-2" },
  };
  const FINISHED: DeliveredNotification = {
    eventId: "evt_finished",
    target: { kind: "finished", computerId: "cmp_1", workspaceId: "ws_1", sessionId: "sess-3" },
  };

  /** One computer. `int-1` waits for an answer there, and `int-2` has one. */
  async function renderDelivered(status = "online") {
    const interaction = {
      kind: "permission",
      session_id: "sess-1",
      interaction_id: "int-1",
      provider_request_id: "req-1",
      status: "pending",
      created_at: "2026-12-21T12:00:00Z",
    };
    const read = jest.fn(async (_target: RequestTarget): Promise<RequestRecord> => ({
      read: { kind: "permission", status: "resolved", decision: "allow-once" },
      computerName: "",
      session: null,
      interaction: null,
      permission: null,
    }));
    const needsYou: Partial<NeedsYouApi> = {
      list: async () => [
        { computer: { id: "cmp_1", name: "devbox", status }, interactions: [interaction] },
      ],
      read,
    };
    let shown = [PENDING, ANSWERED, FINISHED];
    const notifications: Partial<NotificationsApi> = {
      delivered: async () => shown,
      dismiss: async eventIds => {
        shown = shown.filter(({ eventId }) => !eventIds.includes(eventId));
      },
    };
    const fixture = createFixtureDataSource({ latencyMs: 0 });
    const source = {
      ...fixture,
      needsYou: { ...fixture.needsYou, ...needsYou },
      notifications: { ...fixture.notifications, ...notifications },
    };
    const tree = () => (
      <DataSourceProvider value={source}>
        <SessionProvider initial={SIGNED_IN}>
          <NeedsYouProvider>
            <CredentialsProvider>
              <DeliveredNotifications />
            </CredentialsProvider>
          </NeedsYouProvider>
        </SessionProvider>
      </DataSourceProvider>
    );
    const view = await render(tree());
    const settle = () => act(async () => void (await jest.advanceTimersByTimeAsync(10)));
    await settle();
    return {
      read,
      settle,
      shown: () => shown,
      put: (notification: DeliveredNotification) => {
        shown = [...shown, notification];
      },
      update: async () => {
        await view.rerender(tree());
        await settle();
      },
    };
  }

  it("Should go away when their request ended, and only then", async () => {
    const { read, shown } = await renderDelivered();
    expect(shown()).toEqual([PENDING, FINISHED]);
    expect(read).toHaveBeenCalledTimes(1);
  });

  it("Should follow the state of a password request, and never ask for it as an interaction", async () => {
    const password = (requestId: string): DeliveredNotification => ({
      eventId: requestId,
      target: { ...CARD, computerId: "cmp_studio", requestId },
    });
    const { put, read, shown, update } = await renderDelivered();
    read.mockClear();
    // The fixture computer has one open password request.
    put(password("crq_aws"));
    put(password("crq_removed"));
    mockContentVisible = false;
    await update();
    mockContentVisible = true;
    await update();
    expect(shown()).toContainEqual(password("crq_aws"));
    expect(shown()).not.toContainEqual(password("crq_removed"));
    expect(read).not.toHaveBeenCalled();
  });

  it("Should stay while their computer is offline", async () => {
    const { read, shown } = await renderDelivered("offline");
    expect(shown()).toEqual([PENDING, ANSWERED, FINISHED]);
    expect(read).not.toHaveBeenCalled();
  });

  it("Should go away when the user reads their session, and not behind the app lock", async () => {
    const listeners = new Set<(state: AppStateStatus) => void>();
    // The setup of React Native mocks this function, and a restore would remove that mock.
    const setupListen = jest.mocked(AppState.addEventListener).getMockImplementation();
    const listen = jest
      .spyOn(AppState, "addEventListener")
      .mockImplementation((_event, listener) => {
        listeners.add(listener);
        return { remove: () => listeners.delete(listener) } as unknown as NativeEventSubscription;
      });
    mockRoute = { pathname: "/session", params: { computer: "cmp_1", session: "sess-3" } };
    mockContentVisible = false;
    const { put, settle, shown, update } = await renderDelivered();
    expect(shown()).toContain(FINISHED);

    mockContentVisible = true;
    await update();
    expect(shown()).toEqual([PENDING]);

    // The next turn ended while the app was away, without a cover above the session.
    put(FINISHED);
    await act(async () => {
      for (const listener of listeners) listener("active");
    });
    await settle();
    expect(shown()).toEqual([PENDING]);
    listen.mockImplementation(setupListen);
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
