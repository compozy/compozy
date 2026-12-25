import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { cliInvocations, undocumentedCommand } from "../cli-reference-test-utils";

const siteRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const contentRoot = resolve(siteRoot, "content");
const skillRoot = resolve(siteRoot, "../../skills/compozy");
// This post records a release with commands that later releases removed. Its first note says so.
const historicalPost = /^blog\/posts(?:-pt-BR)?\/graph-loop-editor-local-gateway\.mdx$/;
const migrationGuide = /^docs(?:-pt-BR)?\/migration\//;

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
  const matcher = /```(?:bash|sh|shell)(?:[ \t]+[^\n]*)?\n([\s\S]*?)```/g;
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

/** Inline names that a page gives to say that the CLI does not have them. */
const namedAsAbsent = new Set([
  "compozy agent heartbeat refresh",
  "compozy connect",
  "compozy device",
  "compozy gateway",
  "compozy models",
  "compozy pair",
  "compozy scheduler backlog",
  "compozy session heartbeat",
  "compozy session new --permissions",
  "compozy task",
]);

/** The hand-written pages, the posts and the official skill, without the pages about old releases. */
function commandSources(): ManualDoc[] {
  const cliOverviews = ["docs/cli/index.mdx", "docs-pt-BR/cli/index.mdx"].map(path => ({
    path,
    content: readFileSync(resolve(contentRoot, path), "utf8"),
  }));
  const skill = readdirSync(skillRoot, { encoding: "utf8", recursive: true })
    .filter(path => path.endsWith(".md"))
    .map(path => ({
      path: `skills/compozy/${path}`,
      content: readFileSync(resolve(skillRoot, path), "utf8"),
    }));
  return [
    ...listManualDocs(contentRoot).filter(
      doc => !historicalPost.test(doc.path) && !migrationGuide.test(doc.path)
    ),
    ...cliOverviews,
    ...skill,
  ];
}

/** The commands that a page gives outside a shell block: inline code and indented code. */
function inlineCommands(doc: ManualDoc): string[][] {
  const prose = doc.content.replaceAll(/^([ \t]*)```[\s\S]*?^\1```/gm, "");
  return [...prose.matchAll(/`(compozy\s[^`]*)`|^(?: {4,}|\t)(compozy .*)$/gm)]
    .flatMap(match => cliInvocations((match[1] ?? match[2] ?? "").replaceAll("\n", " ")))
    .filter(words => !namedAsAbsent.has(words.join(" ")));
}

function manualCompozyCommandViolations(doc: ManualDoc): string[] {
  return [...extractBashBlocks(doc).flatMap(cliInvocations), ...inlineCommands(doc)].flatMap(
    words => {
      const undocumented = undocumentedCommand(words);
      return undocumented ? [`${doc.path}: ${undocumented} (${words.join(" ")})`] : [];
    }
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

  it("continues a shell line with one backslash and no space after it", () => {
    const brokenContinuation = /(?:\\\\|\\[ \t]+)$/m;
    expect(brokenContinuation.test("compozy status \\\\\n  --json")).toBe(true);
    const violations = commandSources()
      .filter(doc => extractBashBlocks(doc).some(block => brokenContinuation.test(block)))
      .map(doc => doc.path);

    expect(violations).toEqual([]);
  });

  it("uses commands and flags that exist in the generated CLI reference", () => {
    const sources = commandSources();
    expect(sources.some(doc => doc.path === "skills/compozy/SKILL.md")).toBe(true);
    expect(sources.flatMap(manualCompozyCommandViolations)).toEqual([]);
  });

  it("reports an unknown command or flag in a shell block and in a sentence", () => {
    const content = [
      "Run `compozy does-not-exist`, or `compozy gateway status`, not `compozy gateway`.",
      "",
      "```bash",
      'id="$(compozy session create --agent general -o json | jq -r .id)"',
      'compozy session continue "$id" --agent reviewer \\',
      '  --prompt "Review the diff."',
      'compozy --profile marketing session new --name "$id" --folder-name docs',
      "compozy session list --workspace . current",
      "```",
    ].join("\n");

    expect(manualCompozyCommandViolations({ path: "page", content })).toEqual([
      "page: compozy session create (compozy session create --agent general -o json)",
      "page: compozy session continue --prompt (compozy session continue _ --agent reviewer --prompt _)",
      "page: compozy session new --folder-name (compozy --profile marketing session new --name _ --folder-name docs)",
      "page: compozy session list current (compozy session list --workspace . current)",
      "page: compozy does-not-exist (compozy does-not-exist)",
      "page: compozy gateway (compozy gateway status)",
    ]);
  });

  // Invariant: copyable current-product examples never invoke a retired capability.
  // Owner: public documentation contract. Canonical suite: runtime-manual-cli-examples.
  it("does not publish retired product commands in active documentation", () => {
    const violations = ["docs", "docs-pt-BR"]
      .flatMap(root => listManualDocs(resolve(contentRoot, root)))
      .filter(doc => !migrationGuide.test(doc.path))
      .flatMap(doc =>
        extractCodeBlocks(doc).flatMap(block =>
          [
            ...block.body.matchAll(
              /\bcompozy(?:__|\s+)(?:network|bridge|sandbox|memory|dream|notification[-_]preset|gateway|connect|pair|device|task)(?:\b|_)/g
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
