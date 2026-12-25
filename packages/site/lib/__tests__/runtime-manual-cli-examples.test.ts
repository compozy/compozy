import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

const siteRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const contentRoot = resolve(siteRoot, "content");
const cliReferenceRoot = resolve(contentRoot, "docs/cli");
// This post records a release with commands that later releases removed. Its first note says so.
const historicalPost = /^blog\/posts(?:-pt-BR)?\/graph-loop-editor-local-gateway\.mdx$/;

type ManualDoc = {
  path: string;
  content: string;
};

type CodeBlock = {
  language: string;
  body: string;
};

function listManualDocs(dir: string): ManualDoc[] {
  const docs: ManualDoc[] = [];
  for (const entry of readdirSync(dir)) {
    const fullPath = resolve(dir, entry);
    const relPath = relative(contentRoot, fullPath);
    if (/^docs(?:-pt-BR)?\/cli(?:\/|$)/.test(relPath)) {
      continue;
    }

    const stat = statSync(fullPath);
    if (stat.isDirectory()) {
      docs.push(...listManualDocs(fullPath));
      continue;
    }
    if (stat.isFile() && fullPath.endsWith(".mdx")) {
      docs.push({
        path: relPath,
        content: readFileSync(fullPath, "utf8"),
      });
    }
  }
  return docs.sort((left, right) => left.path.localeCompare(right.path));
}

function extractBashBlocks(doc: ManualDoc): string[] {
  const blocks: string[] = [];
  const matcher = /```(?:bash|sh|shell)(?:\s+[^\n]*)?\n([\s\S]*?)```/g;
  for (const match of doc.content.matchAll(matcher)) {
    blocks.push(match[1] ?? "");
  }
  return blocks;
}

function extractCodeBlocks(doc: ManualDoc): CodeBlock[] {
  const blocks: CodeBlock[] = [];
  const matcher = /```([^\n]*)\n([\s\S]*?)```/g;
  for (const match of doc.content.matchAll(matcher)) {
    blocks.push({
      language: (match[1] ?? "").trim(),
      body: match[2] ?? "",
    });
  }
  return blocks;
}

function commandBlocks(command: string): Array<{ path: string; block: string }> {
  return listManualDocs(contentRoot).flatMap(doc =>
    extractBashBlocks(doc)
      .filter(block => block.includes(command))
      .map(block => ({ path: doc.path, block }))
  );
}

function manualDoc(path: string): ManualDoc {
  const doc = listManualDocs(contentRoot).find(candidate => candidate.path === path);
  if (!doc) {
    throw new Error(`manual documentation page not found: ${path}`);
  }
  return doc;
}

function normalizedShellBlocks(doc: ManualDoc): string {
  return extractBashBlocks(doc).join("\n").replaceAll("\\\n", " ");
}

function listCLIReferenceDocs(dir: string): string[] {
  const docs: string[] = [];
  for (const entry of readdirSync(dir)) {
    const fullPath = resolve(dir, entry);
    const stat = statSync(fullPath);
    if (stat.isDirectory()) {
      docs.push(...listCLIReferenceDocs(fullPath));
      continue;
    }
    if (stat.isFile() && fullPath.endsWith(".mdx")) {
      docs.push(readFileSync(fullPath, "utf8"));
    }
  }
  return docs;
}

function generatedCLICommands(): Set<string> {
  const commands = new Set<string>();
  for (const doc of listCLIReferenceDocs(cliReferenceRoot)) {
    const match = doc.match(/^## (compozy(?: [^\n]+)?)/m);
    if (match?.[1]) {
      commands.add(match[1].trim());
    }
  }
  return commands;
}

function commandGroups(generatedCommands: Set<string>): Set<string> {
  return new Set(
    [...generatedCommands]
      .filter(command => command.includes(" "))
      .map(command => command.slice(0, command.lastIndexOf(" ")))
  );
}

// Returns the longest known command of each invocation, or "" when the subcommand does not exist.
// A group is a command of its own, so "compozy removed-verb" still has the known prefix "compozy".
function extractManualCompozyCommandPrefixes(
  line: string,
  generatedCommands: Set<string>,
  groups: Set<string>
): string[] {
  const commands: string[] = [];
  const tokens = line
    .replace(/^[\s$>]+/, "")
    .split(/\s+/)
    .map(token => token.replace(/^[("'`]+|[)"'`,;]+$/g, ""))
    .filter(Boolean);

  for (let index = 0; index < tokens.length; index += 1) {
    if (tokens[index] !== "compozy") {
      continue;
    }

    let longest = "";
    let next = index + 1;
    for (let end = index + 1; end <= tokens.length; end += 1) {
      const candidate = tokens.slice(index, end).join(" ");
      if (generatedCommands.has(candidate)) {
        longest = candidate;
        next = end;
      }
    }
    const unknownSubcommand = groups.has(longest) && /^[a-z][a-z-]*$/.test(tokens[next] ?? "");
    commands.push(unknownSubcommand ? "" : longest);
  }
  return commands;
}

function manualCompozyCommandViolations(): string[] {
  const generatedCommands = generatedCLICommands();
  const groups = commandGroups(generatedCommands);
  return listManualDocs(contentRoot)
    .filter(doc => !historicalPost.test(doc.path))
    .flatMap(doc =>
      extractBashBlocks(doc).flatMap(block =>
        block
          .replaceAll("\\\n", " ")
          .split("\n")
          .filter(line => !/^\s*#/.test(line))
          .flatMap(line =>
            extractManualCompozyCommandPrefixes(line, generatedCommands, groups).map(command => ({
              command,
              line,
            }))
          )
          .filter(({ command }) => command === "")
          .map(({ line }) => `${doc.path}: ${line.trim()}`)
      )
    );
}

describe("manual site CLI examples", () => {
  it("labels manual shell examples that contain compozy commands", () => {
    const shellLanguages = new Set(["bash", "sh", "shell"]);
    const violations = listManualDocs(contentRoot).flatMap(doc =>
      extractCodeBlocks(doc)
        .filter(block => /^\s*(?:[$>]\s*)?compozy(?:\s|$)/m.test(block.body))
        .filter(block => !shellLanguages.has(block.language))
        .map(block => `${doc.path}: ${block.language || "<unlabeled>"}`)
    );

    expect(violations).toEqual([]);
  });

  it("uses command names that exist in the generated CLI reference", () => {
    expect(manualCompozyCommandViolations()).toEqual([]);
  });

  // Invariant: copyable current-product examples never invoke a retired capability.
  // Owner: public documentation contract. Canonical suite: runtime-manual-cli-examples.
  it("does not publish retired product commands in active documentation", () => {
    const violations = ["docs", "docs-pt-BR"]
      .flatMap(root => listManualDocs(resolve(contentRoot, root)))
      .filter(doc => !/^docs(?:-pt-BR)?\/migration\//.test(doc.path))
      .flatMap(doc =>
        extractCodeBlocks(doc).flatMap(block =>
          [
            ...block.body.matchAll(
              /\bcompozy(?:__|\s+)(?:network|bridge|sandbox|memory|dream|notification[-_]preset)(?:\b|_)/g
            ),
          ].map(match => `${doc.path}: ${match[0]}`)
        )
      );

    expect(violations).toEqual([]);
  });

  it("uses generated job IDs for the morning briefing trigger and history", () => {
    const shell = normalizedShellBlocks(manualDoc("docs/examples/morning-briefing-job.mdx"));

    expect(shell).toContain("job_id=\"$(printf '%s' \"$job\" | jq -er '.id')\"");
    expect(shell).toContain('compozy automation jobs trigger "$job_id"');
    expect(shell).toContain('compozy automation runs --job-id "$job_id" -o json');
    expect(shell).not.toContain("compozy automation jobs trigger morning-briefing");
  });

  it("starts each delivery agent the way the CLI expects", () => {
    expect(manualDoc("docs/examples/deliver-small-work.mdx").content).toContain(
      "compozy agent instance create orchestrator --workspace acme"
    );
    expect(manualDoc("docs/examples/deliver-a-spec.mdx").content).toContain(
      'compozy session new --agent spec_conductor --workspace acme --name "Deliver billing-export"'
    );
  });

  it("uses the write-only webhook secret and generated delivery route fields", () => {
    const shell = normalizedShellBlocks(manualDoc("docs/examples/webhook-to-agent-run.mdx"));

    expect(shell).toContain('--webhook-secret-value "$COMPOZY_DEPLOY_WEBHOOK_SECRET"');
    expect(shell).toContain("webhook_id=\"$(printf '%s' \"$trigger\" | jq -er '.webhook_id')\"");
    expect(shell).toContain(
      'webhook_url="http://localhost:2123/api/webhooks/workspaces/${workspace_id}/${endpoint_slug}--${webhook_id}"'
    );
    expect(shell).toContain('curl -sS -X POST "$webhook_url"');
    expect(shell).not.toContain('--webhook-secret "$COMPOZY_DEPLOY_WEBHOOK_SECRET"');
  });

  it("keeps manual spawn examples explicit about bounded child session TTL", () => {
    const violations = commandBlocks("compozy spawn")
      .filter(({ block }) => !block.includes("--ttl-seconds "))
      .map(({ path }) => path);

    expect(violations).toEqual([]);
  });
});
