import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

const siteRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const runtimeRoot = resolve(siteRoot, "content/docs");

function readRuntimeDoc(...parts: string[]): string {
  return readFileSync(resolve(runtimeRoot, ...parts), "utf8");
}

function expectIncludesAll(content: string, values: string[]): void {
  for (const value of values) {
    expect(content).toContain(value);
  }
}

function expectExcludesAll(content: string, values: string[]): void {
  for (const value of values) {
    expect(content).not.toContain(value);
  }
}

describe("loop execution substrate docs", () => {
  it("documents Loop execution inspection, bulk quarantine recovery, and config cap", () => {
    const executions = readRuntimeDoc("loops/executions.mdx");
    const config = readRuntimeDoc("configuration/config-toml.mdx");

    expectIncludesAll(executions, [
      "compozy loop executions",
      "compozy loop execution show",
      "compozy loop execution result",
      "compozy__loop_executions",
      "compozy__loop_execution_result",
      "compozy__loop_nodes_requeue",
      "compozy__loop_nodes_cancel",
      "compozy__loop_nodes_amend",
      "loops/executions/list",
      "loops/executions/get",
      "loops/executions/result",
      "max_active_executions_per_workspace",
      "compozy tasks-archive export",
      "Needs a decision",
      "upgrade_quarantine",
    ]);
    expectExcludesAll(executions, ["--claim-token", '"claim_token":']);

    expectIncludesAll(config, [
      "max_active_executions_per_workspace",
      "task.orchestration.max_active_runs_per_workspace",
      "Retired Task, Autonomy, and Coordinator keys",
      "Role changes are classified `live`",
      "Global `$COMPOZY_HOME/config.toml` values",
      "workspace's `.compozy/config.toml` overlays them",
    ]);
    expectExcludesAll(config, ["[autonomy.coordinator]", "default_ttl ="]);
  });

  it("documents loop.execution.* hooks in the hook catalog and Loop hooks reference", () => {
    const catalog = readRuntimeDoc("hooks/event-catalog.mdx");
    const loopHooks = readRuntimeDoc("loops/hooks.mdx");

    const executionEvents = [
      "loop.execution.enqueued",
      "loop.execution.pre_claim",
      "loop.execution.claimed",
      "loop.execution.lease_extended",
      "loop.execution.lease_expired",
      "loop.execution.lease_recovered",
      "loop.execution.released",
      "loop.execution.completed",
      "loop.execution.failed",
    ];

    expectIncludesAll(catalog, executionEvents);
    expectIncludesAll(loopHooks, executionEvents);
  });

  it("documents Safe Spawn under sessions without Coordinator role rules", () => {
    const safeSpawn = readRuntimeDoc("sessions/safe-spawn.mdx");

    expectIncludesAll(safeSpawn, [
      "compozy spawn",
      "--ttl-seconds",
      "spawn.pre_create",
      "spawn_budget_exhausted",
      "/docs/loops/executions",
    ]);
    expectExcludesAll(safeSpawn, ["[roles.coordinator]", "/docs/autonomy/"]);
  });
});

describe("bundled CompozyOS skill docs", () => {
  it("describes the CompozyOS skill as instructional only and lists contextual references", () => {
    const bundled = readRuntimeDoc("skills/bundled.mdx");

    expectIncludesAll(bundled, [
      "`compozy`",
      "references/tools-and-skills.md",
      "references/native-tools.md",
      "references/tasks-and-orchestration.md",
      "instructional",
      "contextual prompt help",
    ]);
  });
});

describe("generated Loop execution, archive, and spawn CLI references", () => {
  it("lists exact implemented flags for executions, archive export, and spawn", () => {
    const executions = readRuntimeDoc("cli/loop/executions.mdx");
    const execShow = readRuntimeDoc("cli/loop/execution/show.mdx");
    const execResult = readRuntimeDoc("cli/loop/execution/result.mdx");
    const archiveExport = readRuntimeDoc("cli/tasks-archive/export.mdx");
    const spawn = readRuntimeDoc("cli/spawn.mdx");

    expectIncludesAll(executions, ["--run-id", "--node", "--kind", "--status", "--cursor"]);
    expectIncludesAll(execShow, ["--run-id", "--execution"]);
    expectIncludesAll(execResult, ["--run-id", "--execution", "--offset", "--limit", "--output"]);
    expectIncludesAll(archiveExport, ["--out", "--workspace", "--all-profiles", "--force"]);
    for (const content of [executions, execShow, execResult]) {
      expect(content).not.toContain("--claim-token");
    }
    expectIncludesAll(spawn, [
      "--agent",
      "--ttl-seconds",
      "--provider",
      "--model",
      "--role",
      "--tool",
      "--skill",
      "--mcp-server",
      "--workspace-path",
    ]);
  });
});
