import { FIXTURE_NOW, fixtureComputersByStatus } from "@/data/fixtures";
import { toComputerPlatform, type ComputerSnapshot } from "@/data/types";

import { deriveComputerStatus, presentComputerStatus } from "../computer-status";

const { online } = fixtureComputersByStatus;

describe("computer status", () => {
  it.each([
    ["online", "Online"],
    ["offline", "Offline"],
    ["phoneAccessOff", "Phone access off"],
    ["notAllowed", "Phone access not allowed"],
    ["needsPro", "Needs Pro"],
    ["waitingForApproval", "Waiting for approval"],
    ["needsUpdate", "Needs update"],
  ] as const)("Should map %s to the status %s (UT-049)", (fixture, label) => {
    const status = presentComputerStatus(fixtureComputersByStatus[fixture], FIXTURE_NOW, "en");
    expect(status.label).toBe(label);
    expect(status.canOpen).toBe(fixture === "online");
  });

  it.each([
    ["waitingForApproval", "Waiting for approval", "Waiting for approval on Office Mac mini"],
    ["routeStarting", "Starting", "Starting phone access on New MacBook Pro…"],
    [
      "cannotVerify",
      "Can't verify",
      "Can't verify Travel MacBook Air. The connection was blocked.",
    ],
    ["accessUnconfirmed", "Can't confirm access", "Can't confirm access to Home server"],
    ["approvalDenied", "Denied", "Shared Mac Studio denied this phone."],
    ["approvalExpired", "Approval expired", null],
    ["offline", "Offline · last seen 42 min ago", null],
  ] as const)(
    "Should keep the badge of %s short and name the computer in the detail",
    (fixture, line, detail) => {
      expect(
        presentComputerStatus(fixtureComputersByStatus[fixture], FIXTURE_NOW, "en")
      ).toMatchObject({ line, detail });
    }
  );

  it("Should say in Portuguese when an offline computer was last seen", () => {
    const { offline } = fixtureComputersByStatus;
    expect(presentComputerStatus(offline, FIXTURE_NOW, "pt-BR").line).toBe(
      "Offline · última conexão há 42 min"
    );
  });

  it("Should map only computer_update_required to Needs update (UT-050)", () => {
    const refused = (code: string): ComputerSnapshot => ({
      ...online,
      connection: { state: "grant_error", code },
    });
    expect(deriveComputerStatus(refused("computer_update_required"))).toBe("needs_update");
    for (const code of ["rate_limited", "forbidden", "device_revoked", ""]) {
      expect(deriveComputerStatus(refused(code))).toBe("cannot_connect");
    }
  });

  it("Should show the account state before a connection error", () => {
    const limited: ComputerSnapshot = {
      computer: { ...online.computer, planLimited: true, online: false },
      connection: { state: "pin_failed" },
    };
    expect(deriveComputerStatus(limited)).toBe("needs_pro");
  });

  it("Should never offer to open or retry a computer that failed verification", () => {
    const status = presentComputerStatus(fixtureComputersByStatus.cannotVerify, FIXTURE_NOW, "en");
    expect(status).toMatchObject({ status: "cannot_verify", canOpen: false, canRetry: false });
  });

  it("Should read the platform family from the cloud build target", () => {
    expect(toComputerPlatform("darwin_arm64")).toBe("darwin");
    expect(toComputerPlatform("linux_amd64")).toBe("linux");
    expect(toComputerPlatform("windows")).toBe("windows");
    expect(toComputerPlatform("freebsd_amd64")).toBe("unknown");
  });
});
