import { describe, expect, it } from "vitest";

import { automationKeys } from "../query-keys";

describe("automationKeys", () => {
  it("separates job, trigger, and run namespaces", () => {
    // What matters is that the three families can never collide, not how many
    // filter dimensions each currently folds in.
    expect(automationKeys.jobList().slice(0, 5)).toEqual([
      "computer",
      "local",
      "automation",
      "jobs",
      "list",
    ]);
    expect(automationKeys.triggerList().slice(0, 5)).toEqual([
      "computer",
      "local",
      "automation",
      "triggers",
      "list",
    ]);
    expect(automationKeys.runList().slice(0, 5)).toEqual([
      "computer",
      "local",
      "automation",
      "runs",
      "list",
    ]);
  });

  it("separates checks, ready triggers and discarded events by project and profile", () => {
    const one = { profile: "default" };
    const two = { profile: "marketing" };
    expect(automationKeys.triggerTemplates("ws_alpha", one)).not.toEqual(
      automationKeys.triggerTemplates("ws_beta", one)
    );
    expect(automationKeys.triggerTemplates("ws_alpha", one)).not.toEqual(
      automationKeys.triggerTemplates("ws_alpha", two)
    );
    expect(automationKeys.discarded("trigger", "trg_1", one)).not.toEqual(
      automationKeys.discarded("trigger", "trg_1", two)
    );
    expect(automationKeys.discarded("trigger", "trg_1", one)).not.toEqual(
      automationKeys.discarded("job", "trg_1", one)
    );
    expect(automationKeys.projectCheckScript("ws_alpha", "orders.sh")).not.toEqual(
      automationKeys.projectCheckScript("ws_beta", "orders.sh")
    );
  });

  it("distinguishes workspace-scoped filters in list keys", () => {
    expect(automationKeys.jobList({ scope: "workspace", workspace_id: "ws_alpha" })).toEqual([
      "computer",
      "local",
      "automation",
      "jobs",
      "list",
      "workspace",
      "ws_alpha",
      "",
      "",
      "",
      "",
      "",
      "",
      "",
      "",
    ]);
    expect(automationKeys.jobList({ scope: "workspace", workspace_id: "ws_beta" })).toEqual([
      "computer",
      "local",
      "automation",
      "jobs",
      "list",
      "workspace",
      "ws_beta",
      "",
      "",
      "",
      "",
      "",
      "",
      "",
      "",
    ]);
  });

  it("keys All projects reads by their Project filter selection", () => {
    const all = automationKeys.jobList({ all_workspaces: true });
    const narrowed = automationKeys.triggerList({
      all_workspaces: true,
      workspace_ids: ["ws_b", "@user", "ws_b"],
    });
    expect(all[7]).toBe("all:");
    expect(narrowed[7]).toBe("all:@user,ws_b");
    expect(automationKeys.jobList({ scope: "workspace", workspace_id: "ws_a" })[7]).toBe("");
  });

  it("includes package, target, enabled, search and loop filters but never a cursor", () => {
    expect(
      automationKeys.jobList({
        enabled: false,
        limit: 25,
        loop: "delivery",
        q: "review",
        source: "package",
        target: "loop",
      })
    ).toEqual([
      "computer",
      "local",
      "automation",
      "jobs",
      "list",
      "",
      "",
      "",
      "package",
      "loop",
      "false",
      "review",
      "25",
      "delivery",
      "",
    ]);
  });

  it("uses one canonical lens segment for named, default, and aggregate reads", () => {
    const named = automationKeys.jobList({ profile: "growth" });
    const omitted = automationKeys.jobList();
    const explicitFalse = automationKeys.jobList({ all_profiles: false });
    const aggregate = automationKeys.jobList({ all_profiles: true });

    expect(named.at(-1)).toBe("growth");
    expect(omitted).toEqual(explicitFalse);
    expect(aggregate.at(-1)).toBe("@all");
    expect(aggregate).not.toEqual(named);
  });

  it("includes status filters in run-history keys", () => {
    expect(
      automationKeys.jobRuns("job_1", { status: "running", limit: 5, profile: "marketing" })
    ).toEqual([
      "computer",
      "local",
      "automation",
      "jobs",
      "runs",
      "job_1",
      "running",
      "",
      "",
      "5",
      "marketing",
    ]);
    expect(
      automationKeys.triggerRuns("trg_1", { status: "failed", limit: 2, all_profiles: true })
    ).toEqual([
      "computer",
      "local",
      "automation",
      "triggers",
      "runs",
      "trg_1",
      "failed",
      "",
      "",
      "2",
      "@all",
    ]);
  });

  it("keys suggestion lists by exact workspace and status", () => {
    expect(automationKeys.suggestionList("ws_alpha", "pending")).toEqual([
      "computer",
      "local",
      "automation",
      "suggestions",
      "list",
      "ws_alpha",
      "pending",
    ]);
    expect(automationKeys.suggestionList("ws_beta", "dismissed")).toEqual([
      "computer",
      "local",
      "automation",
      "suggestions",
      "list",
      "ws_beta",
      "dismissed",
    ]);
  });
});
