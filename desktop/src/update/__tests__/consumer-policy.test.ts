import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { describe, expect, it } from "vitest";

import { decideAppUpdateAction } from "../consumer-policy";
import {
  parseUpdateOperation,
  type AppOperationPhase,
  type UpdateOperation,
} from "../operation-contract";

function operation(
  phase: AppOperationPhase,
  overrides: Partial<UpdateOperation> = {},
  active = true
): UpdateOperation {
  return {
    schema_version: 1,
    operation_id: "operation-1",
    revision: 4,
    targets: ["app"],
    ...(active ? { active_target: "app" as const } : {}),
    percent: -1,
    app: {
      from_version: "1.0.0",
      to_version: "1.1.0",
      release_tag: "v1.1.0",
      asset: "CompozyOS-1.1.0-arm64.zip",
      digest: "sha256:abc",
      attempt_id: "attempt-1",
      phase,
      consecutive_failures: 0,
    },
    holder: null,
    waiting: "",
    ...overrides,
  };
}

// Invariant: the shell journals ownership before install and only verifies a restart from observed version truth.
// Owner: desktop app-update policy. Canonical suite: consumer-policy.test.ts.
describe("app update consumer policy", () => {
  it.each(["swapping", "health-checking", "finalized"] as const)(
    "Should accept the daemon runtime phase %s before consuming a staged app",
    phase => {
      const staged = operation(
        "staged",
        {
          waiting: "waiting-for-app",
          targets: ["runtime", "app"],
          runtime: {
            from_version: "1.0.0",
            to_version: "1.1.0",
            release_tag: "v1.1.0",
            asset: "runtime.tar.gz",
            digest: "sha256:abc",
            install_method: "desktop-app",
            daemon_restarted: true,
            phase,
          },
        },
        false
      );
      const parsed = parseUpdateOperation(JSON.parse(JSON.stringify(staged)));
      expect(parsed.runtime?.phase).toBe(phase);
      if (phase === "finalized") {
        expect(decideAppUpdateAction(parsed, "1.0.0", new Date("2026-10-18T14:18:00Z"))).toEqual({
          kind: "install",
        });
      }
    }
  );

  it("Should consume a staged app although a newer runtime wrote a phase it does not know", () => {
    const runtime = {
      from_version: "1.0.0",
      to_version: "1.1.0",
      release_tag: "v1.1.0",
      asset: "runtime.tar.gz",
      digest: "sha256:abc",
      install_method: "desktop-app",
      daemon_restarted: true,
      phase: "phase-of-a-newer-runtime",
    };
    const staged = operation(
      "staged",
      { waiting: "waiting-for-app", targets: ["runtime", "app"], runtime },
      false
    );
    expect(decideAppUpdateAction(parseUpdateOperation(staged), "1.0.0", new Date())).toEqual({
      kind: "install",
    });
    const { app: _app, ...runtimeOnly } = staged;
    expect(() => parseUpdateOperation(runtimeOnly)).toThrow(
      "The runtime update operation is invalid."
    );
  });

  it("Should consume only a staged operation handed to the app", () => {
    const staged = operation("staged", { waiting: "waiting-for-app" }, false);
    expect(decideAppUpdateAction(staged, "1.0.0", new Date())).toEqual({ kind: "install" });
    expect(decideAppUpdateAction({ ...staged, waiting: "" }, "1.0.0", new Date())).toEqual({
      kind: "ignore",
    });
  });

  it("Should recover a staged operation after its shell lease expires", () => {
    const staged = operation("staged", {
      holder: {
        pid: 42,
        pid_start_time: "2026-08-16T09:00:00Z",
        surface: "shell",
        executor_generation: "old-shell",
        lease_expires_at: "2026-08-16T09:59:00Z",
      },
    });
    expect(decideAppUpdateAction(staged, "1.0.0", new Date("2026-08-16T10:00:00Z"))).toEqual({
      kind: "recover-install",
    });
    expect(
      decideAppUpdateAction(
        {
          ...staged,
          holder: { ...staged.holder!, lease_expires_at: "2026-08-16T10:01:00Z" },
        },
        "1.0.0",
        new Date("2026-08-16T10:00:00Z")
      )
    ).toEqual({ kind: "wait" });
  });

  it("Should gate verification on installed version truth", () => {
    const handoff = operation("installer-handoff");
    expect(decideAppUpdateAction(handoff, "1.1.0", new Date())).toEqual({
      kind: "verify-restart",
    });
    expect(decideAppUpdateAction(handoff, "1.0.0", new Date())).toEqual({ kind: "wait" });
    const tagged = {
      ...handoff,
      app: { ...handoff.app!, to_version: "v1.1.0" },
    };
    expect(decideAppUpdateAction(tagged, "1.1.0", new Date())).toEqual({
      kind: "verify-restart",
    });
  });

  it("Should fail a silent installer only after its durable watchdog deadline", () => {
    const handoff = operation("installer-handoff");
    const before = {
      ...handoff,
      app: { ...handoff.app!, watchdog_deadline: "2026-08-16T10:01:00Z" },
    };
    const expired = {
      ...handoff,
      app: { ...handoff.app!, watchdog_deadline: "2026-08-16T09:59:00Z" },
    };
    expect(decideAppUpdateAction(before, "1.0.0", new Date("2026-08-16T10:00:00Z"))).toEqual({
      kind: "wait",
    });
    expect(decideAppUpdateAction(expired, "1.0.0", new Date("2026-08-16T10:00:00Z"))).toEqual({
      kind: "fail-silent-install",
      reason: "The app installer did not replace version 1.0.0.",
    });
  });

  it("Should keep archived failures in English when the desktop uses Portuguese", () => {
    const previous = getLocalePreference();
    const now = new Date("2026-08-16T10:00:00Z");
    try {
      setLocalePreference("pt-BR");
      for (const phase of ["applying", "installer-handoff"] as const) {
        const expired = operation(phase);
        const app = { ...expired.app!, watchdog_deadline: "2026-08-16T09:59:00Z" };
        expect(decideAppUpdateAction({ ...expired, app }, "1.0.0", now)).toEqual({
          kind: "fail-silent-install",
          reason:
            phase === "applying"
              ? "The app update did not reach the installer handoff before its deadline."
              : "The app installer did not replace version 1.0.0.",
        });
      }
    } finally {
      setLocalePreference(previous);
    }
  });
});
