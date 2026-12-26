// Suite: Automations URL contract
// Invariant: listing search drops unknown options. Only canonical detail URLs resolve.
// Boundary IN: router search and detail pathnames.
// Boundary OUT: router navigation.
import { defaultParseSearch, defaultStringifySearch } from "@tanstack/react-router";
import { describe, expect, it } from "vitest";

import { parseAutomationDetailPath } from "../automation-detail-path";
import {
  automationRouteHasActiveFilters,
  validateAutomationDetailSearch,
  canonicalAutomationsSearch,
  validateAutomationsSearch,
} from "../automation-route-search";

describe("validateAutomationsSearch", () => {
  it("Should drop unknown start, view and target values", () => {
    expect(validateAutomationsSearch({ start: "bogus", view: "grid", target: "x" })).toEqual({});
  });

  it("Should keep every known listing param", () => {
    expect(
      validateAutomationsSearch({
        start: "event",
        q: " digest ",
        enabled: "true",
        scope: "workspace",
        source: "config",
        target: "loop",
        loop: "software-delivery",
        view: "cards",
      })
    ).toEqual({
      start: "event",
      q: "digest",
      enabled: true,
      scope: "workspace",
      source: "config",
      target: "loop",
      loop: "software-delivery",
      view: "cards",
    });
  });

  it("Should accept a webhook start only as an editor preselection", () => {
    expect(validateAutomationsSearch({ start: "webhook" })).toEqual({});
    expect(validateAutomationsSearch({ create: "1", start: "webhook" })).toEqual({
      create: 1,
      start: "webhook",
    });
  });

  it("F1 keeps `create=1` unquoted through the router's search serialization", () => {
    // The router parses `?create=1` as the number 1; a string "1" would be written back as `"1"`.
    const parsed = validateAutomationsSearch(defaultParseSearch("?create=1&start=event"));
    expect(parsed).toEqual({ create: 1, start: "event" });
    const written = new URLSearchParams(defaultStringifySearch(parsed));
    expect(written.get("create")).toBe("1");
    expect(written.get("start")).toBe("event");
    expect(
      defaultStringifySearch(validateAutomationDetailSearch(defaultParseSearch("?edit=1")))
    ).toBe("?edit=1");
  });

  it("Should treat a Start view as an active filter but not a Loop create seed", () => {
    expect(automationRouteHasActiveFilters({ start: "schedule" })).toBe(true);
    expect(automationRouteHasActiveFilters({ create: "loop", loop: "software-delivery" })).toBe(
      false
    );
    expect(automationRouteHasActiveFilters({})).toBe(false);
  });
});

describe("parseAutomationDetailPath", () => {
  it.each(["jobs", "triggers"])("Should read the canonical %s path only", kind => {
    expect(parseAutomationDetailPath("/automations/" + kind + "/first%20run")).toEqual({
      kind,
      id: "first run",
    });
    expect(parseAutomationDetailPath("/" + kind + "/first%20run")).toBeNull();
    expect(parseAutomationDetailPath("/automations/" + kind + "/first/runs")).toBeNull();
  });
});

describe("canonicalAutomationsSearch", () => {
  it("Should rewrite a URL that carries unknown or empty listing params", () => {
    expect(canonicalAutomationsSearch({ start: "bogus", q: "" })).toEqual({});
    expect(canonicalAutomationsSearch({ start: "event", view: "grid", q: "digest" })).toEqual({
      start: "event",
      q: "digest",
    });
  });

  it("Should leave a canonical listing URL alone", () => {
    expect(canonicalAutomationsSearch({})).toBeNull();
    expect(
      canonicalAutomationsSearch({ start: "schedule", q: "digest", view: "cards" })
    ).toBeNull();
    expect(canonicalAutomationsSearch({ create: "1", start: "webhook" })).toBeNull();
  });
});
