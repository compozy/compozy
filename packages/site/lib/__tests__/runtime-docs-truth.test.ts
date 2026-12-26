import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

const siteRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const repoRoot = resolve(siteRoot, "../..");
const contentRoot = resolve(siteRoot, "content");

type ManualDoc = {
  path: string;
  content: string;
};

function readRepoFile(...parts: string[]): string {
  return readFileSync(resolve(repoRoot, ...parts), "utf8");
}

function listManualDocs(dir: string): ManualDoc[] {
  const docs: ManualDoc[] = [];
  for (const entry of readdirSync(dir)) {
    const fullPath = resolve(dir, entry);
    const relPath = relative(contentRoot, fullPath);
    if (/^docs(?:-pt-BR)?\/(?:cli|api)(?:\/|$)/.test(relPath)) {
      continue;
    }

    const stat = statSync(fullPath);
    if (stat.isDirectory()) {
      docs.push(...listManualDocs(fullPath));
      continue;
    }
    if (stat.isFile() && fullPath.endsWith(".mdx")) {
      docs.push({ path: relPath, content: readFileSync(fullPath, "utf8") });
    }
  }
  return docs.sort((left, right) => left.path.localeCompare(right.path));
}

function listAllDocs(dir: string): ManualDoc[] {
  const docs: ManualDoc[] = [];
  for (const entry of readdirSync(dir)) {
    const fullPath = resolve(dir, entry);
    const stat = statSync(fullPath);
    if (stat.isDirectory()) {
      docs.push(...listAllDocs(fullPath));
      continue;
    }
    if (stat.isFile() && fullPath.endsWith(".mdx")) {
      docs.push({
        path: relative(contentRoot, fullPath),
        content: readFileSync(fullPath, "utf8"),
      });
    }
  }
  return docs.sort((left, right) => left.path.localeCompare(right.path));
}

function manualContent(): string {
  return listManualDocs(contentRoot)
    .map(doc => `\n--- ${doc.path} ---\n${doc.content}`)
    .join("\n");
}

function activeRuntimeDocs(): ManualDoc[] {
  return ["docs", "docs-pt-BR"]
    .flatMap(root => listAllDocs(resolve(contentRoot, root)))
    .filter(doc => !/^docs(?:-pt-BR)?\/migration\//.test(doc.path));
}

function activeRuntimeContent(): string {
  return activeRuntimeDocs()
    .map(doc => `\n--- ${doc.path} ---\n${doc.content}`)
    .join("\n");
}

function extractGoStringConstants(source: string, typeName: string): Set<string> {
  const constants = new Set<string>();
  const matcher = new RegExp(`\\b\\w+\\s+${typeName}\\s*=\\s*"([^"]+)"`, "g");
  for (const match of source.matchAll(matcher)) {
    constants.add(match[1] ?? "");
  }
  return constants;
}

function firstGroups(source: string, pattern: RegExp): string[] {
  return [...source.matchAll(pattern)].map(match => match[1] ?? "");
}

function parseMarkdownTableRow(row: string): string[] {
  return row
    .trim()
    .replace(/^\|/, "")
    .replace(/\|$/, "")
    .split("|")
    .map(cell => cell.trim());
}

function findMarkdownTable(content: string, requiredHeaders: string[]): string[][] {
  const lines = content.split("\n");
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index] ?? "";
    if (!line.trim().startsWith("|")) {
      continue;
    }
    const header = parseMarkdownTableRow(line);
    if (!requiredHeaders.every(required => header.includes(required))) {
      continue;
    }
    const rows: string[][] = [];
    for (let rowIndex = index + 2; rowIndex < lines.length; rowIndex += 1) {
      const row = lines[rowIndex] ?? "";
      if (!row.trim().startsWith("|")) {
        break;
      }
      rows.push(parseMarkdownTableRow(row));
    }
    return rows;
  }
  return [];
}

function lifecycleKeys(source: string): string[] {
  const paths = new Map(
    Array.from(
      source.matchAll(/\b(path\w+)\s*=\s*"([^"]+)"/g),
      match => [match[1], match[2]] as const
    )
  );
  const matrix = /\bvar\s+Matrix\s*=\s*\[\]Rule\s*\{([\s\S]*?)^\}/m.exec(source)?.[1] ?? "";
  return firstGroups(matrix, /\bPattern:\s*([^,]+),/g).map(expression =>
    expression
      .trim()
      .split(/\s*\+\s*/)
      .map(part => paths.get(part) ?? /^"([^"]+)"$/.exec(part)?.[1] ?? part)
      .join("")
  );
}

function documentedConfigKeys(page: string): Set<string> {
  const keys = new Set<string>();
  const add = (path: string) => keys.add(path.replaceAll(/<[\w-]+>/g, "*"));
  const tableName = /`\[\[?([\w.<>-]+)\]\]?`/g;

  // A TOML example has its own table scope, independent of the surrounding reference section.
  const prose = page.replace(
    /^```(\w*)[^\n]*\n([\s\S]*?)^```[ \t]*$/gm,
    (_, language: string, body: string) => {
      if (language === "toml") {
        let scope = "";
        for (const line of body.split("\n")) {
          const table = /^\s*\[\[?([\w.-]+)\]\]?\s*(?:#.*)?$/.exec(line)?.[1];
          if (table) {
            scope = table;
            add(scope);
          }
          const key = /^\s*([\w.-]+)\s*=/.exec(line)?.[1];
          if (key) add(scope ? scope + "." + key : key);
        }
      }
      return "";
    }
  );

  for (const path of firstGroups(prose, /`([\w-]+(?:\.[\w<>-]+)+)`/g)) add(path);
  for (const table of firstGroups(prose, tableName)) add(table);
  for (const section of prose.split(/^#{2,6}\s+/m)) {
    const [intro] = section.split(/^\|/m, 1);
    const heading = /^`\[\[?([\w.<>-]+)\]\]?`/.exec(intro)?.[1];
    // Some sections introduce a single table in the paragraph before the field list.
    const tables = new Set(firstGroups(intro, tableName));
    const scope = heading ?? (tables.size === 1 ? [...tables][0] : undefined);
    if (!scope) continue;
    for (const field of firstGroups(section, /^\|\s*`([\w.-]+)`\s*\|/gm)) {
      add(scope + "." + field);
    }
  }
  return keys;
}

describe.each(["docs", "docs-pt-BR"])("runtime reference in %s", language => {
  const read = (page: string) => readFileSync(resolve(contentRoot, language, page), "utf8");

  it("lists the frontmatter keys the AGENT.md parser accepts", () => {
    const source = readRepoFile("internal/config/agent.go");
    const definition = /type parsedAgentDef struct \{([\s\S]+?)\n\}/.exec(source)?.[1] ?? "";
    const fields = Array.from(definition.matchAll(/yaml:"(\w+)/g), match => match[1]);
    expect(fields.length).toBeGreaterThan(0);
    for (const page of ["configuration/agent-md.mdx", "agents/definitions.mdx"]) {
      const rows = Array.from(read(page).matchAll(/^\|\s*`(\w+)`\s*\|/gm), match => match[1]);
      expect(rows, page).toEqual(expect.arrayContaining(fields));
    }
  });

  it("documents concrete lifecycle keys and links to specialized setting guides", () => {
    const source = readRepoFile("internal/config/lifecycle/lifecycle.go");
    const rules = lifecycleKeys(source);
    expect(rules.length).toBeGreaterThan(0);
    const page = read("configuration/config-toml.mdx");
    const documented = documentedConfigKeys(page);
    for (const pattern of rules) {
      // Retired keys have an archive procedure. A wildcard has no concrete leaf to document.
      if (/^(task|autonomy)(\.|$)/.test(pattern) || pattern.endsWith("*")) continue;
      expect(documented.has(pattern), pattern).toBe(true);
    }
    for (const slug of [
      "browser/settings",
      "terminal/platform-support",
      "configuration/vault",
      "sessions/lifecycle",
      "agents/providers",
      "sessions/permissions",
      "configuration/mcp-json",
    ]) {
      expect(page).toContain("](/docs/" + slug + ")");
    }
  });
});

describe("runtime docs truth", () => {
  it("uses the canonical MCP server resource kind from the runtime codec", () => {
    const mcpResourceSource = readRepoFile("internal/config/mcp_resource.go");
    const resourceDoc = readRepoFile("packages/site/content/docs/resources/index.mdx");
    const kindMatch = mcpResourceSource.match(
      /MCPServerResourceKind\s+resources\.ResourceKind\s*=\s*"([^"]+)"/
    );

    expect(kindMatch?.[1]).toBe("mcp_server");
    expect(resourceDoc).toContain("`mcp_server`");
    expect(resourceDoc).not.toContain("`mcp.server`");
  });

  it("documents resource mutation failures with the statuses used by the API error mapper", () => {
    const errorSource = readRepoFile("internal/api/core/errors.go");
    const resourceStatusMapper = errorSource.match(
      /func StatusForResourceError\(err error\) int \{[\s\S]*?\n\}\n\n\/\//
    )?.[0];
    const resourceDoc = readRepoFile("packages/site/content/docs/resources/index.mdx");

    expect(resourceStatusMapper).toMatch(
      /errors\.Is\(err, resources\.ErrDirectMutationNotAllowed\):\s*return http\.StatusForbidden/
    );
    expect(resourceStatusMapper).toMatch(
      /errors\.Is\(err, resources\.ErrValidation\),[\s\S]*?return http\.StatusUnprocessableEntity/
    );
    expect(resourceDoc).toContain("| `400` on write");
    expect(resourceDoc).toContain("malformed JSON");
    expect(resourceDoc).toContain("| `403` on write/delete");
    expect(resourceDoc).toContain("dedicated lifecycle service");
    expect(resourceDoc).toContain("| `422` on write");
    expect(resourceDoc).toContain(
      "Invalid kind, scope binding, or registered-codec spec validation"
    );
    expect(resourceDoc).not.toContain("missing codec");
    expect(resourceDoc).not.toMatch(/(?:PUT|DELETE) \/api\/resources\/bundle\.activation/);
    expect(resourceDoc).not.toMatch(/\| `400` on write\s+\|\s+Invalid kind/);
  });

  it("does not route session SSE examples through the replay events endpoint", () => {
    const content = manualContent().replaceAll("\\\n", " ");

    expect(content).not.toMatch(
      /curl\s+-N\b[\s\S]{0,240}\/api\/workspaces\/[^/\s]+\/sessions\/[^/\s]+\/events\b/
    );
    expect(content).toContain("/api/workspaces/ws_alpha/sessions/sess_1234/stream");
  });

  it("keeps concrete tool invocation examples tied to compiled builtin tool IDs", () => {
    const toolSource = readRepoFile("internal/tools/builtin_ids.go");
    const builtinToolIDs = extractGoStringConstants(toolSource, "ToolID");
    const content = manualContent();
    const concreteInvocations = [
      ...content.matchAll(/\bcompozy tool invoke\s+(compozy__[a-z0-9_]+)/g),
    ].map(match => match[1] ?? "");

    expect(content).not.toContain("compozy__example_tool");
    expect(concreteInvocations.length).toBeGreaterThan(0);
    expect(concreteInvocations.filter(id => !builtinToolIDs.has(id))).toEqual([]);
  });

  it("keeps operational native-tool documentation matrix explicit and tied to compiled IDs", () => {
    const toolSource = readRepoFile("internal/tools/builtin_ids.go");
    const builtinToolIDs = extractGoStringConstants(toolSource, "ToolID");
    const docs = [
      {
        path: "packages/site/content/docs/agents/model-catalog.mdx",
        headers: ["Native tool", "Purpose"],
        nativeCell: 0,
      },
    ];

    for (const doc of docs) {
      const rows = findMarkdownTable(readRepoFile(doc.path), doc.headers);
      expect(rows.length, doc.path).toBeGreaterThan(0);
      for (const row of rows) {
        const cell = row[doc.nativeCell] ?? "";
        const ids = [...cell.matchAll(/\x60(compozy__[a-z0-9_]+)\x60/g)].map(
          match => match[1] ?? ""
        );
        const explicitException = /\bn\/a\b/i.test(cell);
        expect(ids.length > 0 || explicitException, doc.path + ": " + row.join(" | ")).toBe(true);
        expect(
          ids.filter(id => !builtinToolIDs.has(id)),
          doc.path + ": " + cell
        ).toEqual([]);
      }
    }
  });

  it("keeps file locations aligned with the workspace manifest path", () => {
    const fileLocations = readRepoFile(
      "packages/site/content/docs/configuration/file-locations.mdx"
    );

    expect(fileLocations).toContain("<workspace>/.compozy/workspace.toml");
  });

  it.each(["docs", "docs-pt-BR"])("locates each named path of the home in %s", locale => {
    const home = readRepoFile("internal/config/home.go");
    const names = firstGroups(home, /^\s+\w+Name\s*=\s*"([^"]+)"/gm);
    const page = readRepoFile("packages/site/content", locale, "configuration/file-locations.mdx");
    const segments = new Set(page.split(/[`/\s]/));

    expect(names).toContain("compozy.db");
    expect(names.filter(name => !segments.has(name))).toEqual([]);
  });

  it.each(["docs", "docs-pt-BR"])("lists each public environment variable in %s", locale => {
    const readers = [
      "internal/account/environment.go",
      "internal/api/httpapi/static.go",
      "internal/cli/client_request_timeout.go",
      "internal/cli/language.go",
      "internal/cli/mcp_serve.go",
      "internal/cli/profile_flag.go",
      "internal/cli/workspace_resolution.go",
      "internal/cloudclient/client.go",
      "internal/session/manager_start_env.go",
      "internal/update/types.go",
      "internal/vault/crypto.go",
    ].map(path => ({ path, names: firstGroups(readRepoFile(path), /"(COMPOZY_[A-Z_]+)"/g) }));
    const installer = "scripts/install.template.sh";
    readers.push({
      path: installer,
      names: firstGroups(readRepoFile(installer), /^ {2}(COMPOZY_[A-Z_]+)/gm),
    });
    const page = readRepoFile("packages/site/content", locale, "configuration/env-vars.mdx");
    const listed = new Set(firstGroups(page, /^\| `(COMPOZY_[A-Z_]+)`/gm));

    expect(readers.filter(reader => reader.names.length === 0)).toEqual([]);
    expect(
      readers.flatMap(({ path, names }) =>
        names.filter(name => !listed.has(name)).map(name => `${path}: ${name}`)
      )
    ).toEqual([]);
  });

  it("keeps retired Task interfaces out of current instructions", () => {
    const docs = [
      ...activeRuntimeDocs(),
      { path: "README.md", content: readRepoFile("README.md") },
    ];
    const retired =
      /\b(?:task_runs|ClaimNextRun|HeartbeatRunLease|task\.run_recovered|supervised_silence_exhausted)\b|\bcompozy task\s|\/api\/tasks\b|\bcompozy__task_|\btasks\.run\./;
    const violations: string[] = [];
    for (const { path, content } of docs) {
      // Preserve the parser's forbidden-field table and explicit examples of rejected configuration.
      const text = content
        .replace("`tasks`, `task_runs`, `scheduler`, `lease`", "")
        .replace("`tasks.run.task_runtime_rules`", "")
        .replace("`compozy__task_*`", "");
      const match = retired.exec(text);
      if (match) violations.push(path + ": " + match[0]);
    }
    expect(violations).toEqual([]);
  });

  it("keeps prod-ready hard-cut surfaces out of current runtime docs", () => {
    const content = activeRuntimeContent();
    const forbiddenSnippets = [
      "/api/daemon/status",
      "/api/observe/health",
      "/api/observe/events",
      "compozy observe health",
      "compozy observe events",
      "pending_changes",
      "network.presence.active_window_minutes",
      "useNetworkPresence",
      "use-network-presence",
      "skills.shadow",
      "daemonUnavailableError",
      "ProviderConfig.Aliases",
      "[notifications.presets",
    ];

    // Retired memory, Dream, Knowledge, and CompozyOS-side compaction surfaces. Each pattern is
    // bounded so daemon.memory_report_interval, the runtime.memory doctor probe and its "[memory]"
    // log prefix, "in-memory" stores, spec-cycle workflow memory, and the kept
    // session.compaction_fired and session.compaction.requested events stay legal. "[memory]" only counts as a TOML table header.
    const retiredMemorySurfaces = [
      /\bcompozy memory\b/,
      /\/api\/memory\b/,
      /\bcompozy(?:_host)?__memory/,
      /(?:^|\|)[ \t]*(?:#{1,6}[ \t]+)?`?\[memory(?:\.[a-z_]+)*\]`?[ \t]*(?:$|\||#)/m,
      /\[memory(?:\.[a-z_]+)+\]/,
      /\[roles\.(?:dream|memory_extractor|memory_controller)\]/,
      /\bmemory\.consolidated\b/,
      /\bdreaming-curator\b/,
      /checkpoint_summary/,
      /\[session\.compaction\]|\bsession\.compaction\.(?!requested\b)[a-z_]/,
      /\bpressure_threshold\b/,
      /\/knowledge(?![\w-])/,
      /\bworkspace-knowledge\b/,
      /\bmemory_policy\b/,
      /\bmemory\.backend\b/,
      /\bmemory-backend\b/,
    ];

    for (const snippet of forbiddenSnippets) {
      expect(content).not.toContain(snippet);
    }
    const retiredMemoryViolations = activeRuntimeDocs().flatMap(doc =>
      retiredMemorySurfaces
        .filter(surface => surface.test(doc.content))
        .map(surface => `${doc.path}: ${surface}`)
    );
    expect(retiredMemoryViolations).toEqual([]);
    expect(content).not.toMatch(/\/api\/support\/bundle(?!s)/);
    expect(content).not.toMatch(/\/api\/providers\/(?:\{provider_id\}|[a-z0-9_-]+)\/models/);
  });
});
