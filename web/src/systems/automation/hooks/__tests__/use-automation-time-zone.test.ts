// Suite: Automation schedule zone.
// Invariant: sentences read schedules in the automation.timezone override, else the zone an unset
// override inherits (defaults.timezone, else UTC), else the host zone an older daemon reports.
// Owning layer: automation system hook helper.
import { describe, expect, it } from "vitest";

import { automationTimeZoneOf } from "../use-automation-time-zone";

const runtime = { host_timezone: "Asia/Tokyo", inherited_timezone: "Europe/Paris" };

describe("automationTimeZoneOf", () => {
  it("Should prefer an explicit automation zone", () => {
    expect(
      automationTimeZoneOf({ config: { timezone: "America/Sao_Paulo" }, runtime } as never)
    ).toBe("America/Sao_Paulo");
  });

  it("Should use the inherited zone while the override is unset", () => {
    expect(automationTimeZoneOf({ config: { timezone: "" }, runtime } as never)).toBe(
      "Europe/Paris"
    );
  });

  it("Should fall back to the host zone for a daemon without an inherited zone", () => {
    expect(
      automationTimeZoneOf({
        config: { timezone: "" },
        runtime: { host_timezone: "Asia/Tokyo" },
      } as never)
    ).toBe("Asia/Tokyo");
  });

  it("Should read a stored Local zone as the zone of the daemon host", () => {
    expect(automationTimeZoneOf({ config: { timezone: "Local" }, runtime } as never)).toBe(
      "Asia/Tokyo"
    );
  });

  it("Should stay undefined before settings load", () => {
    expect(automationTimeZoneOf(undefined)).toBeUndefined();
  });
});
