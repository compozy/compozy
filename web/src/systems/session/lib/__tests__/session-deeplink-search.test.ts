import { describe, expect, it } from "vitest";

import { takeSessionFindTarget, validateSessionDeepLinkSearch } from "../session-deeplink-search";

describe("validateSessionDeepLinkSearch", () => {
  it("Should resolve an empty search to no confirmation state", () => {
    expect(validateSessionDeepLinkSearch({})).toEqual({});
  });

  it("Should preserve replayable confirmation and decline states", () => {
    expect(validateSessionDeepLinkSearch({ workspaceSwitch: "confirm" })).toEqual({
      workspaceSwitch: "confirm",
    });
    expect(validateSessionDeepLinkSearch({ workspaceSwitch: "declined" })).toEqual({
      workspaceSwitch: "declined",
    });
  });

  it("Should drop untrusted values instead of manufacturing a confirmation payload", () => {
    expect(validateSessionDeepLinkSearch({ workspaceSwitch: "ws_06366aad69887872" })).toEqual({});
    expect(validateSessionDeepLinkSearch({ workspaceSwitch: true })).toEqual({});
    expect(
      validateSessionDeepLinkSearch({
        workspaceSwitch: { workspaceId: "ws_06366aad69887872", workspaceName: "primary" },
      })
    ).toEqual({});
  });

  it("Should discard unknown search keys so no extra state reaches the route", () => {
    expect(
      validateSessionDeepLinkSearch({
        workspaceSwitch: "confirm",
        workspaceName: "primary",
        workspaceId: "ws_06366aad69887872",
      })
    ).toEqual({ workspaceSwitch: "confirm" });
  });

  it("Should keep only the open board drawer state", () => {
    expect(validateSessionDeepLinkSearch({ drawer: "open", workspace: "ws_a" })).toEqual({
      drawer: "open",
      workspace: "ws_a",
    });
    expect(validateSessionDeepLinkSearch({ drawer: "closed" })).toEqual({});
    expect(validateSessionDeepLinkSearch({ drawer: true })).toEqual({});
  });
});

describe("takeSessionFindTarget", () => {
  it("Should consume a source turn only once and preserve the workspace selector", () => {
    const search = validateSessionDeepLinkSearch({ turn: "turn-7", workspace: "ws_a" });
    const taken = takeSessionFindTarget(search);
    expect(taken).toEqual({
      rest: { workspace: "ws_a" },
      target: { turnId: "turn-7", text: "", sequence: null },
    });
    expect(takeSessionFindTarget(taken?.rest)).toBeNull();
  });

  it("Should read the words and the message one time and leave the rest of the route", () => {
    const search = validateSessionDeepLinkSearch({
      at: "42",
      computer: "cmp-1",
      find: " build cache ",
      workspace: "ws_a",
    });
    const taken = takeSessionFindTarget(search);
    expect(taken).toEqual({
      rest: { computer: "cmp-1", workspace: "ws_a" },
      target: { sequence: 42, text: "build cache" },
    });
    expect(takeSessionFindTarget(taken?.rest)).toBeNull();
  });

  it("Should take keys that name no message out of the route too", () => {
    expect(takeSessionFindTarget({ at: 7, drawer: "open" })).toEqual({
      rest: { drawer: "open" },
      target: null,
    });
    // The router reads digits as a number. They are still the text to find.
    expect(takeSessionFindTarget({ at: "-3", find: 404 })).toEqual({
      rest: {},
      target: { sequence: null, text: "404" },
    });
  });
});
