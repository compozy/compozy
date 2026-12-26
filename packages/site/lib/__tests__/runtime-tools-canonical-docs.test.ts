import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

const siteRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const runtimeRoot = resolve(siteRoot, "content/docs");

function readDoc(...parts: string[]): string {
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

describe("tool-first canonical surface docs", () => {
  it.each(["docs", "docs-pt-BR"])(
    "makes every native tool and toolset discoverable in %s",
    language => {
      const toolsRoot = resolve(siteRoot, "../../internal/tools");
      const contentRoot = resolve(siteRoot, "content", language);
      const read = (path: string) => readFileSync(resolve(contentRoot, path), "utf8");
      const catalog = JSON.parse(
        readFileSync(resolve(toolsRoot, "builtin/testdata/native-tool-catalog.json"), "utf8")
      ) as Array<{ tool_id: string }>;
      const definitions = ["builtin_ids.go", "builtin_ids_browser.go", "builtin_loop_ids.go"]
        .map(path => readFileSync(resolve(toolsRoot, path), "utf8"))
        .join("\n");
      const toolsets = Array.from(
        definitions.matchAll(/\bToolsetID\s*=\s*"(compozy__\w+)"/g),
        match => match[1]
      );
      expect(toolsets.length).toBeGreaterThan(0);
      const { pages } = JSON.parse(read("tools/reference/meta.json")) as { pages: string[] };
      expect(read("tools/meta.json")).toContain('"reference"');
      expect(read("index.mdx")).toContain('href="/docs/tools/reference"');
      const overview = read("tools/toolsets.mdx");
      const index = read("tools/reference/index.mdx");
      for (const id of toolsets) {
        const slug = id.slice("compozy__".length).replaceAll("_", "-");
        expect(overview).toContain("`" + id + "`");
        expect(pages).toContain(slug);
        expect(index).toContain("](/docs/tools/reference/" + slug + ")");
      }
      const entries = pages.flatMap(page =>
        Array.from(
          read("tools/reference/" + page + ".mdx").matchAll(/^## `(compozy__\w+)`$/gm),
          match => match[1]
        )
      );
      expect(new Set(entries)).toEqual(new Set(catalog.map(({ tool_id }) => tool_id)));
    }
  );

  it("documents default discovery toolsets and the tool/operator split in agent docs", () => {
    const agentMd = readDoc("configuration/agent-md.mdx");
    const definitions = readDoc("agents/definitions.mdx");

    expectIncludesAll(agentMd, [
      "`compozy__bootstrap`",
      "`compozy__catalog`",
      "`compozy__tool_search`",
      "`compozy__tool_info`",
      "Operator-only management",
      "MCP OAuth login/logout",
    ]);
    expectIncludesAll(definitions, [
      "`compozy__bootstrap` and `compozy__catalog`",
      "resolve canonical `compozy__tool_search`",
      "canonical `compozy__tool_info`",
      "harness-returned tool reference",
      "canonical `compozy__skill_search`",
      "and `compozy__skill_view`",
      "Operator-only management",
    ]);
  });

  it("documents tool-callable Loop executions without raw claim tokens", () => {
    const executions = readDoc("loops/executions.mdx");

    expectIncludesAll(executions, [
      "compozy__loop_executions",
      "compozy__loop_execution_result",
      "compozy__loop_nodes_requeue",
      "compozy__loop_nodes_cancel",
      "compozy__loop_nodes_amend",
      "`compozy__loops`",
    ]);
    expectExcludesAll(executions, ["--claim-token", '"claim_token":']);
  });

  it("documents tool-callable hooks, automation, and extension lifecycle", () => {
    const hooksIndex = readDoc("hooks/index.mdx");
    const hooksDecl = readDoc("hooks/declaration.mdx");
    const automationIndex = readDoc("automation/index.mdx");
    const extensionsInstall = readDoc("extensions/install.mdx");

    expectIncludesAll(hooksIndex, [
      "`compozy__hooks`",
      "`compozy__hooks_create`",
      "`compozy__hooks_update`",
      "`compozy__hooks_delete`",
      "hook_source_immutable",
      "tool_approval_required",
    ]);
    expectIncludesAll(hooksDecl, [
      "`compozy__hooks_list`",
      "`compozy__hooks_info`",
      "`compozy__hooks_events`",
      "`compozy__hooks_runs`",
      "hook_source_immutable",
    ]);
    expectIncludesAll(automationIndex, [
      "`compozy__automation`",
      "`compozy__automation_jobs_create`",
      "`compozy__automation_triggers_create`",
      "automation_scope_forbidden",
      "automation_secret_input_forbidden",
      "webhook_secret_ref",
    ]);
    expectIncludesAll(extensionsInstall, [
      "`compozy__extensions`",
      "`compozy__extensions_install`",
      "`compozy__extensions_remove`",
      "`compozy__extensions_inventory`",
      "`compozy__resources_snapshot`",
      "`resources/list`",
      "`resources/get`",
      "`resources/snapshot`",
      "extension_source_forbidden",
      "tool_approval_required",
    ]);
    expect(extensionsInstall).not.toContain("`compozy__extensions_preview`");
    expectExcludesAll(extensionsInstall, ["compozy__bundles", "compozy__bundles_activate"]);
  });

  it("documents MCP auth as status-only on the tool surface", () => {
    const configToml = readDoc("configuration/config-toml.mdx");

    expectIncludesAll(configToml, [
      "`compozy__mcp_status`",
      "`compozy__mcp_auth_status`",
      "operator flows available through CLI, HTTP, and UDS",
      "omitted from callable discovery",
      "compozy mcp auth login",
      "compozy mcp auth logout",
    ]);
  });

  it("documents restart-required lifecycle truth for config-backed hook and extension mutations", () => {
    const configToml = readDoc("configuration/config-toml.mdx");

    expectIncludesAll(configToml, [
      "`hooks.*` and `extensions.*`",
      "`applied=false`",
      '`lifecycle="restart-required"`',
      '`next_action="restart-daemon"`',
    ]);
  });

  it("does not advertise raw claim_token CLI flags in Loop execution CLI pages", () => {
    const cliPages = [
      "cli/loop/executions.mdx",
      "cli/loop/execution/show.mdx",
      "cli/loop/execution/result.mdx",
    ];
    for (const page of cliPages) {
      const content = readDoc(page);
      expectExcludesAll(content, ["--claim-token", "$CLAIM_TOKEN"]);
    }
  });
});
