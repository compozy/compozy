import { createHash, randomUUID } from "node:crypto";
import { mkdir, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Locator, Page, TestInfo } from "@playwright/test";

import { sessionWindow } from "../fixtures/os-navigation";
import { createNamedSessionForAgent, prepareShell } from "../fixtures/os-shell-helpers";
import type { BrowserRuntime } from "../fixtures/runtime";
import { runBrowserRuntimeCLIJSON } from "../fixtures/scenario-contracts";
import { sessionWindowSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";

const agent = "unified-tools";
const command = 'python3 -c "\nimport sys\nsys.exit(1)\n"';
const stderr = "Script stopped before the report was ready.";
const rowSlot = '[data-slot="tool-call-row"]';
const verbSlot = '[data-slot="tool-call-row-tool"]';
const previewSlot = '[data-slot="tool-call-row-preview"]';
const triggerSlot = '[data-slot="tool-call-row-trigger"]';
const badgesSlot = '[data-slot="tool-call-row-badges"]';

function call(id: string, title: string, kind: string, input: Record<string, unknown>) {
  return { kind: "tool_call", tool_call_id: id, title, tool_kind: kind, raw_input: input };
}

const families = [
  {
    start: call("read", "view_file", "read", { AbsolutePath: "src/report.ts" }),
    family: "read",
    active: "Reading",
    past: "Read",
    target: "src/report.ts",
  },
  {
    start: call("edit", "apply_patch", "edit", { TargetFile: "src/chart.ts" }),
    family: "edit",
    active: "Editing",
    past: "Edited",
    target: "src/chart.ts",
  },
  {
    start: call("search", "grep_search", "search", { Query: "renderChart" }),
    family: "search",
    active: "Searching",
    past: "Searched",
    target: "renderChart",
  },
  {
    start: call("command", "exec_command", "execute", { cmd: "go test ./charts" }),
    family: "execute",
    active: "Running",
    past: "Ran",
    target: "go test ./charts",
  },
  {
    start: call("issues", "MCP", "other", {
      server: "github",
      tool: "search_issues",
      arguments: { query: "chart labels" },
    }),
    family: "mcp",
    active: "Using search issues",
    past: "Used search issues",
    target: "chart labels",
  },
  {
    start: call("native", "MCP Tool compozy__tool_search", "other", {
      ServerName: "compozy-hosted-tools",
      ToolName: "compozy__tool_search",
      Arguments: { query: "workspace" },
    }),
    family: "toolSearch",
    active: "Searching tools",
    past: "Searched tools",
    target: "workspace",
  },
];

// The driver starts one ACP session per runtime. Separate updates let the operator
// inspect every pending call before the permission response releases the results.
function finish(toolCallId: string) {
  return {
    kind: "driver_control",
    driver_control: {
      action: "write_raw_jsonrpc",
      raw_jsonrpc: JSON.stringify({
        jsonrpc: "2.0",
        method: "session/update",
        params: {
          sessionId: `${agent}-session-1`,
          update: {
            sessionUpdate: "tool_call_update",
            toolCallId,
            status: "completed",
            rawOutput: { content: "Complete" },
          },
        },
      }),
    },
  };
}

function permission(id: string, kind: "read" | "edit", file: string, decision: string) {
  return {
    kind: "permission",
    tool_call_id: id,
    tool_kind: kind,
    title: file,
    path: file,
    raw_input: { file_path: file },
    expect_decision: decision,
  };
}

function outcome(id: string, reason: string) {
  return {
    ...call(id, "Bash", "execute", { command: `publish ${id}` }),
    status: "failed",
    raw_output: { isError: true, structuredContent: { error: { reason_codes: [reason] } } },
  };
}

function turn(name: string, steps: object[]) {
  return { name, match: { turn_source: "user", user_text: name }, steps };
}

const hiddenWord = "missingLedgerColumn";
const reportImage =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";

const turns = [
  turn("inspect a large report", [
    {
      ...call("report-edit", "Edit", "edit", {
        file_path: "report.ts",
        old_string: "const previous = 1;",
        new_string: "const current = 2;\nreturn current;",
      }),
      status: "completed",
      raw_output: { content: "File changed. ".repeat(420) },
    },
    {
      ...call("report-check", "Bash", "execute", { command: "check report.ts" }),
      status: "failed",
      content_text: "Command exited with code 7",
      raw_output: { stderr: hiddenWord + " " + "invalid row ".repeat(450), exit_code: 7 },
    },
    {
      ...call("report-image", "Read", "read", { file_path: "report.png" }),
      status: "completed",
      raw_output: [
        { type: "text", text: "Report preview. ".repeat(320) },
        { type: "image", source: { type: "base64", media_type: "image/png", data: reportImage } },
      ],
    },
    { kind: "assistant", text: "Report complete." },
  ]),
  turn("inspect tools", [
    ...families.map(item => item.start),
    permission("edit", "edit", "src/chart.ts", "allow-once"),
    ...families.map(item => finish(item.start.tool_call_id)),
    { kind: "assistant", text: "Inspection complete." },
  ]),
  turn("run script", [
    {
      ...call("script", "Bash", "execute", { command }),
      status: "failed",
      content_text: "Command exited with code 1",
      raw_output: { stderr, exit_code: 1 },
    },
    { kind: "assistant", text: "Script complete." },
  ]),
  turn("review requests", [
    call("denied", "Edit", "edit", { file_path: "protected.ts" }),
    permission("denied", "edit", "protected.ts", "reject-once"),
    outcome("expired", "approval_timed_out"),
    permission("manual", "edit", "manual.ts", "allow-once"),
    { ...call("manual", "Edit", "edit", { file_path: "manual.ts" }), status: "completed" },
    permission("matched", "read", "notes.md", "allow-once"),
    { ...call("matched", "Read", "read", { file_path: "notes.md" }), status: "completed" },
    {
      ...permission("independent", "read", "audit.md", "allow-once"),
      title: "MCP Tool compozy__workspace_list",
    },
    { kind: "assistant", text: "Requests complete." },
  ]),
  turn("summarize work", [
    { kind: "thought", text: "Check the report first." },
    { ...call("report", "Read", "read", { file_path: "report.md" }), status: "completed" },
    {
      ...call("schema", "Read", "read", {
        file_path: "/home/agent/.local/share/agy-acp-quotio/v1/mcp/tools/schema.json",
      }),
      status: "completed",
    },
    outcome("blocked", "policy_denied"),
    outcome("late", "approval_timed_out"),
    {
      ...call("fallback", "compozy__session_export", "other", { query: "export" }),
      status: "completed",
    },
    { ...call("author", "ext__reports__lookup", "other", { query: "Q4" }), status: "completed" },
  ]),
  turn("monitor work", [
    call("live", "Read", "read", { file_path: "progress.md" }),
    { kind: "driver_control", driver_control: { action: "block_until_cancel" } },
  ]),
];

test.use({
  locale: "en-US",
  viewport: { width: 1600, height: 1000 },
  runtimeOptions: async ({ browserName: _browserName }, use, info) => {
    const fixturePath = info.outputPath("unified-tools.json");
    const fixture = {
      version: 2,
      agents: [{ name: agent, provider: "acpmock", permissions: "approve-reads", turns }],
    };
    await writeFile(fixturePath, JSON.stringify(fixture));
    await use({
      extensionsAllowUnverified: true,
      toolsExternalDefault: "enabled",
      seed: { mockAgents: [{ fixturePath, fixtureAgent: agent }] },
    });
  },
});

async function openSession(page: Page, runtime: BrowserRuntime) {
  const workspace = await prepareShell(page, runtime);
  const session = await createNamedSessionForAgent(runtime, workspace.id, "Tool report", agent);
  await page.goto(runtime.url(`/agents/${agent}/sessions/${session.id}`), {
    waitUntil: "domcontentloaded",
  });
  const win = sessionWindow(page, session.id);
  const ui = sessionWindowSelectors(win, page);
  await expect(ui.composerTextarea).toBeEnabled();
  const send = async (message: string) => {
    await ui.composerTextarea.fill(message);
    await ui.composerTextarea.press("Enter");
  };
  return { win, ui, send, api: `/api/workspaces/${workspace.id}/sessions/${session.id}` };
}

function rowFor(win: Locator, target: string) {
  const preview = win.page().locator(previewSlot).filter({ hasText: target });
  return win.locator(rowSlot).filter({ has: preview });
}

test("E2E-001 preserves tool families and targets from the live transcript through reload", async ({
  appPage: page,
  runtime,
}) => {
  const { win, ui, api } = await openSession(page, runtime);
  // A separate client submits the prompt. The page must receive the transcript stream.
  const response = await fetch(runtime.url(`${api}/prompt`), {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({
      message: "inspect tools",
      message_id: randomUUID(),
      idempotency_key: randomUUID(),
    }),
  });
  expect(response.ok).toBe(true);
  await expect(ui.permissionPrompt).toBeVisible();
  await expect(win.getByTestId("live-tool")).toHaveAttribute(
    "data-parallel",
    String(families.length)
  );
  await win.getByTestId("live-tool-parallel").click();
  for (const { family, active, target } of families) {
    const live = win.getByTestId("live-tool-row").filter({ hasText: target });
    await expect(live.getByTestId("live-tool-label")).toHaveAccessibleName(`${active} ${target}`);
    await expect(live.getByText(active, { exact: true })).toBeVisible();
    await expect(live.getByText(target, { exact: true })).toBeVisible();
    await expect(live.locator("[data-family]")).toHaveAttribute("data-family", family);
  }
  await ui.permissionAllowOnce.click();
  await response.text();

  const expectSettled = async () => {
    await expect(win.getByText("Inspection complete.")).toBeVisible();
    const fold = win.getByTestId("turn-fold-row");
    await expect(fold).toBeVisible();
    if ((await fold.getAttribute("aria-expanded")) === "false") await fold.click();
    await expect(win.locator(rowSlot)).toHaveCount(families.length);
    for (const { family, past, target } of families) {
      const row = rowFor(win, target);
      await expect(row.locator(verbSlot)).toHaveText(past);
      await expect(row.locator(previewSlot)).toHaveText(target);
      await expect(row.locator("[data-family]")).toHaveAttribute("data-family", family);
    }
    const badges = rowFor(win, "chart labels").locator(badgesSlot);
    await expect(badges.locator('[data-slot="pill"]')).toHaveText("github");
  };
  await expectSettled();
  await page.reload({ waitUntil: "domcontentloaded" });
  await expectSettled();
});

test("E2E-002 keeps a failed multiline command collapsed and exposes both inspector views", async ({
  appPage: page,
  runtime,
}) => {
  const { win, send } = await openSession(page, runtime);
  await send("run script");
  await expect(win.getByText("Script complete.")).toBeVisible();
  await win.getByTestId("turn-fold-row").click();
  const row = win.locator(rowSlot);
  await expect(row).toHaveAttribute("data-expanded", "false");
  await expect(row).toHaveAttribute("data-status", "absorbed");
  await expect(row.locator(verbSlot)).toHaveText("Ran");
  await expect(row.locator(previewSlot)).toHaveText('python3 -c "…"');
  await expect(row.locator(badgesSlot).locator('[data-tone="destructive"]')).toHaveText("exit 1");
  await expect(row).not.toContainText(stderr);
  await expect(row).not.toContainText("Command exited");
  const inspector = row.getByTestId("tool-call-inspector");
  await expect(inspector).toHaveCount(0);
  await row.locator(triggerSlot).click();
  await expect(inspector).toBeVisible();
  await expect(inspector.getByTestId("bash-command")).toHaveText(`$ ${command}`);
  await expect(inspector.getByTestId("bash-stderr")).toHaveText(stderr);
  const toggle = inspector.getByTestId("tool-call-raw-toggle");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  await expect(inspector.getByTestId("bash-command")).toBeVisible();
  await expect(inspector).toContainText(JSON.stringify(command));
  await expect(inspector).toContainText('"exit_code": 1');
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(inspector).not.toContainText('"exit_code": 1');
  await expect(inspector.getByTestId("bash-stderr")).toHaveText(stderr);
});

test("E2E-003 distinguishes denials and timeouts and places each approval once", async ({
  appPage: page,
  runtime,
}) => {
  const { win, ui, send } = await openSession(page, runtime);
  await send("review requests");
  const subject = win.getByTestId("permission-dock-subject");
  await expect(subject).toHaveText("protected.ts");
  await win.getByTestId("permission-reject-once").click();
  await expect(subject).toHaveText("manual.ts");
  await ui.permissionAllowOnce.click();
  await expect(win.getByText("Requests complete.")).toBeVisible();
  await expect(win.getByTestId("permission-rejected-notice")).toHaveAttribute(
    "data-decision",
    "reject-once"
  );
  await win.getByTestId("turn-fold-row").click();

  const denied = rowFor(win, "protected.ts");
  await expect(denied).toHaveAttribute("data-status", "declined");
  const declineBadge = denied.locator('[data-status="declined"][data-tone="neutral"]');
  await expect(declineBadge).toHaveText("Declined");
  await expect(denied.locator(verbSlot)).toHaveText("Edit");
  await expect(denied).not.toContainText(/failed|error|rejected|denied/i);
  const expired = rowFor(win, "publish expired");
  await expect(expired).toHaveAttribute("data-status", "timed_out");
  const timeoutBadge = expired.locator('[data-status="timed_out"][data-tone="warning"]');
  await expect(timeoutBadge).toHaveText("Timed out");
  await expect(win.locator(`${rowSlot}[data-status="failed"]`)).toHaveCount(0);

  const allowed = win.getByTestId("permission-allowed-receipt");
  const policy = allowed.and(win.locator('[data-actor="policy"]'));
  const audit = win.getByTestId("turn-permissions-audit");
  await expect(audit.getByRole("button")).toHaveAccessibleName("Turn permissions audit (1)");
  await expect(allowed).toHaveCount(1);
  await expect(allowed).toHaveAttribute("data-actor", "you");
  await expect(allowed).toBeVisible();

  const linked = rowFor(win, "notes.md");
  await linked.locator(triggerSlot).click();
  const section = linked.getByTestId("tool-call-inspector").getByTestId("tool-call-permission");
  const receipt = section.getByTestId("permission-allowed-receipt");
  await expect(receipt).toHaveAttribute("data-actor", "policy");
  await expect(receipt).toBeVisible();
  await expect(policy).toHaveCount(1);
  await audit.getByRole("button").click();
  await expect(audit.getByTestId("permission-allowed-receipt")).toContainText("audit.md");
  await expect(policy).toHaveCount(2);
  await linked.locator(triggerSlot).click();
  await expect(win.getByTestId("tool-call-permission")).toHaveCount(0);
  await expect(policy).toHaveCount(1);
});

// Register a real descriptor so the daemon records the author's verb at ingestion.
async function installReports(runtime: BrowserRuntime, dir: string) {
  const sdk = fileURLToPath(new URL("../../../sdk/typescript/src/index.ts", import.meta.url));
  await mkdir(dir, { recursive: true });
  const source = `
    import { Extension } from ${JSON.stringify(sdk)};
    const extension = new Extension({
      name: "reports", version: "0.1.0", description: "Read reports.",
      subprocess: { command: "node", args: ["index.cjs"] },
    });
    extension.tool("lookup", {
      description: "Find a report for a quarter.", friendlyVerb: "Find report", preview: "query",
      readOnly: true, inputSchema: { type: "object", properties: { query: { type: "string" } } },
    }, () => ({ content: [{ type: "text", text: "Q4" }], truncated: false, bytes: 2, duration_ms: 0 }));
    void extension.start();
  `;
  await writeFile(path.join(dir, "index.ts"), source);
  const manifest = {
    scripts: {
      build: "bun build index.ts --target=node --format=cjs --outfile=dist/index.cjs",
      start: "node dist/index.cjs",
    },
  };
  await writeFile(path.join(dir, "package.json"), JSON.stringify(manifest));
  const build = await runBrowserRuntimeCLIJSON<{ generation_dir: string }>(
    runtime,
    ["extension", "build", dir],
    { timeoutMs: 300_000 }
  );
  await runBrowserRuntimeCLIJSON(runtime, [
    "extension",
    "install",
    build.generation_dir,
    "--allow-unverified",
    "--yes",
  ]);
  const state = async () => {
    const result = await runtime.requestJSON<{ extension: { state: string } }>(
      "/api/extensions/reports"
    );
    return result.extension.state;
  };
  await expect.poll(state, { timeout: 60_000 }).toBe("active");
}

test("E2E-004 switches languages in place across settled work and a running call", async ({
  appPage: page,
  runtime,
}, info) => {
  test.setTimeout(600_000);
  await installReports(runtime, info.outputPath("reports"));
  const { win, ui, send } = await openSession(page, runtime);
  await send("summarize work");
  const summary = win.getByTestId("work-summary-label");
  await expect(summary).toContainText("1 timed out");
  await expect(ui.composerStopButton).toBeHidden();
  await send("monitor work");
  const live = win.getByTestId("live-tool-label");
  await expect(live).toHaveAccessibleName("Reading progress.md");
  await summary.click();
  const entries = win.getByTestId("work-summary-entries");
  await expect(entries.locator(":scope > .session-rail-step")).toHaveCount(7);
  const report = rowFor(win, "report.md");
  await report.locator(triggerSlot).click();
  const internal = entries.getByTestId("internal-reads-disclosure");
  const denied = rowFor(win, "publish blocked");
  const expired = rowFor(win, "publish late");

  const declineBadge = denied.locator('[data-slot="pill"][data-status="declined"]');
  const timeoutBadge = expired.locator('[data-slot="pill"][data-status="timed_out"]');
  for (const locale of ["en", "pt-BR", "en"]) {
    const pt = locale === "pt-BR";
    if ((await page.locator("html").getAttribute("lang")) !== locale) {
      await page.locator('[data-slot="os-rail-language"]').click();
      const name = pt ? "Português (Brasil)" : "English";
      await page.getByRole("option", { name, exact: true }).click();
      await expect(page.getByTestId("os-rail-language-menu")).toHaveCount(0);
    }
    await expect(page.locator("html")).toHaveAttribute("lang", locale);
    await expect(summary).toHaveText(
      pt
        ? "Executou 2 comandos · Leu report.md · 1 chamada MCP · Usou 1 ferramenta · 1 raciocínio · recusadas: 1 · expiradas: 1"
        : "Ran 2 commands · Read report.md · 1 MCP call · Used 1 tool · 1 thought · 1 declined · 1 timed out"
    );
    await expect(live).toHaveAccessibleName(pt ? "Lendo progress.md" : "Reading progress.md");
    await expect(report.locator(verbSlot)).toHaveText(pt ? "Leu" : "Read");
    await expect(report.getByTestId("tool-call-raw-toggle")).toHaveAccessibleName(
      pt ? "Payload bruto" : "Raw payload"
    );
    await expect(declineBadge).toHaveText(pt ? "Recusada" : "Declined");
    await expect(timeoutBadge).toHaveText(pt ? "Expirou" : "Timed out");
    await expect(denied.locator(triggerSlot)).toHaveAccessibleName(
      pt ? "Executar Alternar chamada de ferramenta (recusada)" : "Run Toggle tool call (declined)"
    );
    await expect(rowFor(win, "export").locator(verbSlot)).toHaveText(
      pt ? "Usou session export" : "Used session export"
    );
    await expect(rowFor(win, "Q4").locator(verbSlot)).toHaveText("Find report");
    await expect(internal.getByRole("button")).toHaveAccessibleName(
      pt ? "1 leitura interna de configuração" : "1 internal setup read"
    );
    await expect(rowFor(win, "schema.json")).toHaveCount(0);
  }
  await internal.getByRole("button").click();
  const schema = internal.locator(".session-rail .session-rail-step").locator(previewSlot);
  await expect(schema).toContainText("schema.json");
  await ui.composerStopButton.click();
  await expect(live).toHaveCount(0);
});

async function captureDetailState(
  page: Page,
  info: TestInfo,
  state: string,
  target: Locator,
  reveal: () => Promise<void> = () => target.scrollIntoViewIfNeeded()
) {
  const root = page.locator("html");
  for (const viewport of [
    { width: 2560, height: 1440 },
    { width: 320, height: 800 },
  ]) {
    await page.setViewportSize(viewport);
    const host = viewport.width === 320 ? "os-dock-tabbar-trailing" : "os-rail-foot";
    const toggle = page.locator(`[data-slot="${host}"] button[data-resolved-theme]`);
    for (const theme of ["dark", "light"]) {
      if ((await root.getAttribute("data-theme")) !== theme) await toggle.click();
      await expect(root).toHaveAttribute("data-theme", theme);
      await page.evaluate(async () => {
        await document.fonts.ready;
      });
      await reveal();
      await expect(target).toBeVisible();
      await expect(target).toBeInViewport();
      await page.screenshot({
        animations: "disabled",
        path: info.outputPath(`tool-details-${state}-${theme}-${viewport.width}.png`),
      });
    }
  }
  await page.setViewportSize({ width: 1600, height: 1000 });
}

// Find owns the transcript and its nested payload scrollers. A resize changes both.
// Check each line of the active word against clipping and other controls above it.
async function revealOutputMatch(input: Locator, matched: Locator) {
  await input.press("Enter");
  await expect(matched).toHaveAttribute("data-field", "output");
  await expect
    .poll(() =>
      matched.evaluate((field, word) => {
        const active = Array.from(CSS.highlights.get("session-find-active") ?? []);
        const hit = active.find(
          range => field.contains(range.startContainer) && range.toString() === word
        );
        if (!(hit instanceof Range)) return false;
        const text = hit.startContainer.parentElement;
        const boxes = Array.from(hit.getClientRects());
        return (
          boxes.length > 0 &&
          boxes.every(
            box =>
              box.width > 0 &&
              box.height > 0 &&
              text?.contains(document.elementFromPoint(box.left + 1, box.top + 1)) &&
              text.contains(document.elementFromPoint(box.right - 1, box.bottom - 1))
          )
        );
      }, hiddenWord)
    )
    .toBe(true);
}

test("E2E-002 loads omitted edit and shell results only on disclosure or Find", async ({
  appPage: page,
  runtime,
}, info) => {
  const { win, send, api } = await openSession(page, runtime);
  await send("inspect a large report");
  await expect(win.getByText("Report complete.")).toBeVisible();

  const reads: string[] = [];
  page.on("request", request => {
    const url = new URL(request.url());
    if (url.pathname.startsWith(`${api}/transcript/tools/`)) reads.push(url.pathname);
  });
  // The first page must omit the payloads. A later refetch cannot repair a full initial read.
  const pageResponse = page
    .waitForEvent("framenavigated", frame => frame === page.mainFrame())
    .then(() =>
      page.waitForResponse(response => new URL(response.url()).pathname === `${api}/transcript`)
    );
  await page.reload({ waitUntil: "domcontentloaded" });
  const response = await pageResponse;
  const params = new URL(response.url()).searchParams;
  expect(params.get("tool_details")).toBe("reference");
  expect(params.get("tool_images")).toBe("reference");
  expect(response.ok()).toBe(true);
  const transcript = await response.json();
  const imageBytes = Buffer.from(reportImage, "base64");
  const digest = createHash("sha256").update(imageBytes).digest("hex");
  expect(
    transcript.entries.flatMap((entry: { message: { parts: unknown[] } }) => entry.message.parts)
  ).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        toolCallId: "report-edit",
        details: expect.objectContaining({ omitted: true, additions: 2, deletions: 1 }),
      }),
      expect.objectContaining({
        toolCallId: "report-check",
        details: expect.objectContaining({ omitted: true, exit_code: 7 }),
      }),
      expect.objectContaining({
        toolCallId: "report-image",
        details: expect.objectContaining({
          omitted: true,
          images: [{ mime: "image/png", bytes: imageBytes.length, digest }],
        }),
      }),
    ])
  );
  await expect(win.getByText("Report complete.")).toBeVisible();
  const fold = win.getByTestId("turn-fold-row");
  if ((await fold.getAttribute("aria-expanded")) === "false") await fold.click();
  const edit = rowFor(win, "report.ts").filter({
    has: page.locator(verbSlot, { hasText: "Edited" }),
  });
  const shell = rowFor(win, "check report.ts");
  await expect(edit).toHaveAttribute("data-expanded", "false");
  await expect(edit).toContainText("+2");
  await expect(edit).toContainText("−1");
  await expect(shell).toHaveAttribute("data-expanded", "false");
  await expect(shell.locator(verbSlot)).toHaveText("Ran");
  await expect(shell.locator(badgesSlot)).toContainText("exit 7");
  const image = win.getByRole("button", { name: "Open image 1" }).locator("img");
  await expect(image).toHaveAttribute(
    "src",
    `${api}/transcript/images/${digest}?tool_call_id=report-image`
  );
  await image.scrollIntoViewIfNeeded();
  await expect
    .poll(() => image.evaluate(node => (node as HTMLImageElement).naturalWidth))
    .toBeGreaterThan(0);
  expect(reads).toHaveLength(0);

  let release!: () => void;
  const held = new Promise<void>(resolve => {
    release = resolve;
  });
  await page.route(
    `**${api}/transcript/tools/report-edit?*`,
    async route => {
      await held;
      await route.fulfill({ status: 503, json: { error: "unavailable" } });
    },
    { times: 1 }
  );
  await edit.locator(triggerSlot).click();
  const spinner = edit.getByLabel("Loading tool details…");
  try {
    await expect(spinner).toBeVisible();
    // The spinner rotates continuously. Its enclosing body has stable bounds for scrolling.
    const body = edit.locator('[data-slot="tool-call-row-body"]');
    await captureDetailState(page, info, "loading", spinner, () => body.scrollIntoViewIfNeeded());
  } finally {
    release();
  }
  const retry = edit.getByRole("button", { name: "Retry" });
  await expect(edit.getByRole("alert")).toHaveText("Couldn't load tool details");
  await captureDetailState(page, info, "retry", retry);
  await retry.click();
  const diff = edit.getByTestId("edit-content");
  await expect(diff).toContainText("const current = 2;");
  await expect(diff).toContainText("const previous = 1;");
  await captureDetailState(page, info, "diff", diff);
  await edit.locator(triggerSlot).click();
  await edit.locator(triggerSlot).click();
  await expect(diff).toBeVisible();
  await edit.locator(triggerSlot).click();
  expect(reads).toEqual(Array(2).fill(`${api}/transcript/tools/report-edit`));

  await page.keyboard.press("ControlOrMeta+f");
  const input = win.getByTestId("session-find-input");
  await input.fill(hiddenWord);
  await expect(win.getByTestId("session-find-match")).toHaveCount(1);
  await input.press("Enter");
  const matched = shell.getByTestId("tool-matched-field");
  await expect(matched).toContainText(hiddenWord);
  await expect(shell).toHaveAttribute("data-expanded", "true");
  await expect
    .poll(() =>
      page.evaluate(() =>
        Array.from(CSS.highlights.get("session-find-active") ?? [], range => range.toString())
      )
    )
    .toContain(hiddenWord);
  await captureDetailState(page, info, "find", matched, () => revealOutputMatch(input, matched));
  expect(reads.at(-1)).toBe(`${api}/transcript/tools/report-check`);
});
