import { createMemoryStore } from "@/data/key-value-store";
import { ALL_PROJECTS_ID } from "@/data/session-summary";

import {
  PendingOpens,
  readNotificationLink,
  readNotificationOpen,
} from "../notifications/notification-open";

const FIELDS = {
  event_id: "evt_1",
  kind: "needs_you",
  computer_id: "cmp_1",
  workspace_id: "ws_1",
  session_id: "sess-1",
  request_id: "int-01JFA3M9K7TR",
};
const CARD = {
  kind: "needs_you",
  computerId: "cmp_1",
  workspaceId: "ws_1",
  sessionId: "sess-1",
  requestId: "int-01JFA3M9K7TR",
};

describe("the target of a notification (US-020.AC-2)", () => {
  it("Should name the exact card, and the transcript of a finished turn", () => {
    expect(readNotificationOpen(FIELDS)).toEqual({ eventId: "evt_1", target: CARD });
    expect(readNotificationOpen({ ...FIELDS, kind: "finished" })?.target).toEqual({
      kind: "finished",
      computerId: "cmp_1",
      workspaceId: "ws_1",
      sessionId: "sess-1",
    });
  });

  it.each(["apr_12", "int-12", "crq_12"])(
    "Should open the original request for reminder %s on both platforms",
    requestId => {
      for (const kind of ["needs_you", "reminder"]) {
        const fields = { ...FIELDS, kind, request_id: requestId };
        expect(readNotificationOpen(fields)?.target).toEqual({ ...CARD, requestId });
        expect(
          readNotificationLink("compozy://notification?" + new URLSearchParams(fields))?.target
        ).toEqual({ ...CARD, requestId });
      }
    }
  );
  it("Should open a reminder without a request ID on both platforms", () => {
    const fields = { ...FIELDS, kind: "reminder", request_id: "" };
    const target = {
      kind: "reminder",
      computerId: "cmp_1",
      workspaceId: "ws_1",
      sessionId: "sess-1",
    };
    expect(readNotificationOpen(fields)?.target).toEqual(target);
    expect(
      readNotificationLink(`compozy://notification?${new URLSearchParams(fields)}`)?.target
    ).toEqual(target);
  });
  it("Should open a session of All projects, which has an empty workspace ID, on both platforms", () => {
    const fields = { ...FIELDS, workspace_id: "", request_id: "apr_12" };
    const target = { ...CARD, workspaceId: ALL_PROJECTS_ID, requestId: "apr_12" };
    expect(readNotificationOpen(fields)?.target).toEqual(target);
    expect(
      readNotificationLink(`compozy://notification?${new URLSearchParams(fields)}`)?.target
    ).toEqual(target);
  });
  it("Should read the same target from the Android link", () => {
    const query = new URLSearchParams(FIELDS).toString();
    expect(readNotificationLink(`compozy://notification?${query}`)?.target).toEqual(CARD);
    expect(readNotificationLink(`compozy://sessions?${query}`)).toBeNull();
  });

  // UT-046
  it("Should open the session of an agent notice, with no request, on both platforms", () => {
    const { request_id: _request, ...fields } = { ...FIELDS, kind: "notice" };
    const target = {
      kind: "notice",
      computerId: "cmp_1",
      workspaceId: "ws_1",
      sessionId: "sess-1",
    };
    expect(readNotificationOpen(fields)?.target).toEqual(target);
    expect(
      readNotificationLink(`compozy://notification?${new URLSearchParams(fields)}`)?.target
    ).toEqual(target);
  });

  it.each(["needs_you_list", "finished_list", "notice_list"])(
    "Should read the list from the Android link of a group: %s",
    kind => {
      const query = new URLSearchParams({ event_id: "list:evt_1", kind }).toString();
      expect(readNotificationLink(`compozy://notification?${query}`)).toEqual({
        eventId: "list:evt_1",
        target: { kind },
      });
    }
  );

  it.each([
    ["a path in an ID", { session_id: "../../v1/devices" }],
    ["a query in an ID", { request_id: "int-1?decision=allow" }],
    ["an invalid reminder request", { kind: "reminder", request_id: "../../approval" }],
    ["a missing workspace", { workspace_id: undefined }],
    ["a missing request", { request_id: undefined }],
    ["an unknown kind", { kind: "approve" }],
    ["a notice without a session", { kind: "notice", session_id: undefined }],
    ["a long ID", { computer_id: "c".repeat(129) }],
  ])("Should open no screen for %s", (_name, patch) => {
    expect(readNotificationOpen({ ...FIELDS, ...patch })).toEqual({
      eventId: "evt_1",
      target: null,
    });
  });
});

describe("PendingOpens", () => {
  it("Should forget a queued tap at sign-out", () => {
    const opens = new PendingOpens(createMemoryStore());
    opens.receive(readNotificationOpen(FIELDS));
    opens.clear();
    expect(opens.take()).toBeNull();
  });
  it("Should give a tap once, also when Android starts the app with the same link again", () => {
    const store = createMemoryStore();
    const first = new PendingOpens(store);
    first.receive(readNotificationOpen(FIELDS));
    expect(first.hasPending()).toBe(true);
    expect(first.take()).toEqual(CARD);
    expect(first.take()).toBeNull();

    const relaunched = new PendingOpens(store);
    relaunched.receive(readNotificationOpen(FIELDS));
    expect(relaunched.take()).toBeNull();
    relaunched.receive(readNotificationOpen({ ...FIELDS, event_id: "evt_2" }));
    expect(relaunched.take()).toEqual(CARD);
  });

  // UT-046
  it("Should keep the notice of a cold start, and announce the notice of an open app", () => {
    const notice = { ...FIELDS, kind: "notice", request_id: "" };
    const target = {
      kind: "notice",
      computerId: "cmp_1",
      workspaceId: "ws_1",
      sessionId: "sess-1",
    };
    const opens = new PendingOpens(createMemoryStore());
    // The system gives the tap before any screen listens.
    opens.receive(readNotificationOpen(notice));
    const listener = jest.fn();
    const stop = opens.subscribe(listener);
    expect(opens.hasPending()).toBe(true);
    expect(opens.take()).toEqual(target);

    listener.mockClear();
    opens.receive(readNotificationOpen({ ...notice, event_id: "evt_2" }));
    expect(listener).toHaveBeenCalledTimes(1);
    expect(opens.take()).toEqual(target);
    stop();
  });
});
