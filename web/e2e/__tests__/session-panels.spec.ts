import { execFile } from "node:child_process";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import { reloadDaemonServedPage } from "../fixtures/navigation";
import type { BrowserRuntime, RuntimePaths, WorkspacePayload } from "../fixtures/runtime";
import { runBrowserRuntimeCLIJSON } from "../fixtures/scenario-contracts";
import { seedSessionsBoard } from "../fixtures/sessions-board";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace } from "../fixtures/workspace";

// Invariant: an extension panel activated by the session's annotation shares the session's right
// region with Review. Review and the panel exclude each other without changing Review's diff mode.
// The panel's size and root tab are per session: a second window and a reload show the same
// state. A stopped extension process turns the panel into a crash band with Retry, and the
// transcript still takes a prompt (E2E-004).
// Owner: session window right region + panel host against a real daemon and a real Go extension.
// Block rendering, store reducers and reconnect timing are owned by the Vitest suites.
// Use the blank page fixture: the seeder restarts the daemon, so loading the app before seeding
// races its module downloads.

const execFileAsync = promisify(execFile);
const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..", "..", "..");
const fixturePath = path.join(
  repoRoot,
  "internal/testutil/acpmock/testdata/browser_session_changes_fixture.json"
);
const agentName = "session-changes-agent";
const extensionName = "panel-e2e";
const annotationNamespace = "panel-e2e";
const panelTitle = "E2E board";
const panelId = `ext.${extensionName}.board`;
const crashToolId = `ext__${extensionName.replaceAll("-", "_")}__crash`;
const rightRegionKey = "compozy:session:right-region:v1";
const buildTimeoutMs = 300_000;

test.use({
  viewport: { width: 1600, height: 1000 },
  runtimeOptions: {
    extensionsAllowUnverified: true,
    // The crash tool runs through `compozy tool invoke`, outside any session.
    toolsExternalDefault: "enabled",
    seed: { mockAgents: [{ fixturePath, fixtureAgent: agentName }] },
  },
});

// The panel's source tool reads the same tree that the program opens. The crash tool writes a
// marker beside the binary and exits; every later start sees the marker and exits at once, so the
// panel cannot reconnect and settles on the crash band.
const panelExtensionSource = `package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	compozysdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

func main() {
	marker := crashMarker()
	if _, err := os.Stat(marker); err == nil {
		fmt.Fprintln(os.Stderr, "panel-e2e: crash marker found, exiting")
		os.Exit(1)
	}
	extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
		Name:        "${extensionName}",
		Version:     "0.1.0",
		Description: "Session panel E2E fixture",
		Subprocess:  compozysdk.DescribeSubprocess{Command: "./bin"},
		Resources: compozysdk.DescribeResources{SessionPanels: []contracts.SessionPanelManifest{{
			ID: "board", Title: "${panelTitle}", Icon: "activity", Program: true,
			Activation: &contracts.PanelActivation{Annotation: contracts.PanelAnnotationMatch{
				Namespace: "${annotationNamespace}", Kinds: []string{"lead"},
			}},
			Source: contracts.PanelSource{Tool: "ext__${extensionName.replaceAll("-", "_")}__panel_read"},
		}}},
	})
	must(compozysdk.Tool[compozysdk.PanelReadRequest](extension, "panel_read", compozysdk.ToolOptions{
		Description: "Read the E2E board panel",
		ReadOnly:    true,
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, req compozysdk.ToolRequest[compozysdk.PanelReadRequest]) (compozysdk.ToolResult, error) {
		tree := board(req.Input.SessionID)
		return compozysdk.StructuredResult(contracts.PanelSourceResult{Tree: &tree})
	}))
	must(compozysdk.Tool[struct{}](extension, "crash", compozysdk.ToolOptions{
		Description: "Stop the extension process and keep it stopped",
		// Read-only keeps the CLI call free of an approval prompt in the isolated runtime.
		ReadOnly:    true,
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, compozysdk.ToolRequest[struct{}]) (compozysdk.ToolResult, error) {
		if err := os.WriteFile(marker, []byte("crashed\\n"), 0o600); err != nil {
			return compozysdk.ToolResult{}, err
		}
		time.AfterFunc(200*time.Millisecond, func() { os.Exit(1) })
		return compozysdk.TextResult("stopping"), nil
	}))
	must(extension.SessionPanel("board", compozysdk.PanelHandlers{
		Open: func(_ context.Context, req compozysdk.PanelOpenRequest) (compozysdk.Panel, error) {
			return board(req.Session.ID), nil
		},
	}))
	must(extension.Run(context.Background()))
}

func crashMarker() string {
	executable, err := os.Executable()
	if err != nil {
		return filepath.Join(os.TempDir(), "panel-e2e.crashed")
	}
	return filepath.Join(filepath.Dir(executable), "panel-e2e.crashed")
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func metric(label, value string) contracts.PanelMetric {
	return contracts.PanelMetric{Label: label, Value: json.RawMessage(value)}
}

func board(sessionID string) compozysdk.Panel {
	return panel.New(
		panel.Header(contracts.PanelBlock{Title: "Board header", Subtitle: sessionID}),
		panel.Tabs(
			panel.Tab("overview", "Overview",
				panel.Text(contracts.PanelBlock{Text: "Overview body"}),
				panel.MetricGrid(contracts.PanelBlock{Metrics: []contracts.PanelMetric{
					metric("Members", "3"), metric("Open items", "1"),
				}}),
			),
			panel.Tab("details", "Details",
				panel.Text(contracts.PanelBlock{Text: "Details body"}),
				panel.MetricGrid(contracts.PanelBlock{Metrics: []contracts.PanelMetric{
					metric("Commits", "7"),
				}}),
			),
		),
	)
}
`;

interface StoredRightRegion {
  kind: string;
  panel?: string;
  sizes: { extension: Record<string, string> };
  tabs: Record<string, string>;
}

function requireLaunchPaths(runtime: BrowserRuntime): RuntimePaths {
  if (!runtime.paths) throw new Error("session panel E2E requires launch-mode runtime paths");
  return runtime.paths;
}

/** The workspace rooted at the seeded repository, so Review reads its diff. */
async function resolveWorkspace(runtime: BrowserRuntime): Promise<WorkspacePayload> {
  return runtime.resolveWorkspace(requireLaunchPaths(runtime).workspaceDir);
}

async function git(root: string, ...args: string[]) {
  await execFileAsync(
    "git",
    [
      "-c",
      "user.name=e2e",
      "-c",
      "user.email=e2e@example.com",
      "-c",
      "commit.gpgsign=false",
      ...args,
    ],
    { cwd: root }
  );
}

/** main: one commit; feat/panel: an uncommitted edit and an untracked file, so Review has a diff. */
async function seedBranchRepository(root: string) {
  await writeFile(path.join(root, "README.md"), "# Fixture\n\nFirst line.\n");
  await git(root, "init", "-q", "-b", "main");
  await git(root, "add", ".");
  await git(root, "commit", "-q", "-m", "base");
  await git(root, "checkout", "-q", "-b", "feat/panel");
  await writeFile(path.join(root, "README.md"), "# Fixture\n\nFirst line.\nSecond line.\n");
  await writeFile(path.join(root, "notes.txt"), "untracked note\n");
}

/** A live session: seeded catalog rows have no by-id read, so a window cannot show them. */
async function createLiveSession(runtime: BrowserRuntime, workspaceId: string): Promise<string> {
  const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, name: "Panel lead", workspace: workspaceId }),
  });
  await expect
    .poll(async () => {
      const result = await runtime.requestJSON<{ session: { state: string } }>(
        `/api/workspaces/${workspaceId}/sessions/${session.id}`
      );
      return result.session.state;
    })
    .toBe("active");
  return session.id;
}

async function installPanelExtension(runtime: BrowserRuntime, root: string) {
  const sourceDir = path.join(root, extensionName);
  await mkdir(sourceDir, { recursive: true });
  await writeFile(
    path.join(sourceDir, "go.mod"),
    `module example.com/${extensionName}

go 1.26.4

require github.com/compozy/compozy/sdk/go v0.0.0

replace github.com/compozy/compozy/sdk/go => ${path.join(repoRoot, "sdk", "go")}
`
  );
  await writeFile(path.join(sourceDir, "main.go"), panelExtensionSource);
  const build = await runBrowserRuntimeCLIJSON<{ generation_dir: string }>(
    runtime,
    ["extension", "build", sourceDir],
    { timeoutMs: buildTimeoutMs }
  );
  await runBrowserRuntimeCLIJSON(runtime, [
    "extension",
    "install",
    build.generation_dir,
    "--allow-unverified",
    "--yes",
  ]);
  await expect
    .poll(
      async () =>
        (
          await runtime.requestJSON<{ extension: { state: string } }>(
            `/api/extensions/${extensionName}`
          )
        ).extension.state,
      { timeout: 60_000 }
    )
    .toBe("active");
}

/**
 * Opens a session window through the window-manager authority. The open carries no client, so it
 * lands as a tab without activating it; the tab click shows it.
 */
async function openSessionWindow(
  page: Page,
  runtime: BrowserRuntime,
  workspaceId: string,
  sessionId: string,
  windowId: string
): Promise<Locator> {
  const base = `/api/workspaces/${encodeURIComponent(workspaceId)}/window-manager`;
  const snapshot = await runtime.requestJSON<{ revision: number }>(base);
  await runtime.requestJSON(`${base}/commands`, {
    method: "POST",
    body: JSON.stringify({
      workspace_id: workspaceId,
      command_id: "window.open",
      expected_revision: snapshot.revision,
      actor: { kind: "e2e", id: "session-panels" },
      origin: "web-e2e",
      payload: {
        window: {
          id: windowId,
          app: "session",
          instance_key: sessionId,
          route: {
            pathname: `/agents/${encodeURIComponent(agentName)}/sessions/${encodeURIComponent(sessionId)}`,
            search: {},
          },
          desktop_id: "desktop-default",
        },
      },
    }),
  });
  return activateWindow(page, windowId);
}

async function activateWindow(page: Page, windowId: string): Promise<Locator> {
  await page
    .getByTestId("os-tab-bar")
    .locator(`[role="tab"][data-lead-window-id="${windowId}"]`)
    .click();
  // The window surface holds both its head (with the panel toggles) and its body.
  const surface = page.getByTestId(`os-window-${windowId}`);
  await expect(surface).toBeVisible();
  return surface;
}

/** The panel's share of the split, so windows of one size compare without pixel rounding. */
async function panelShare(surface: Locator): Promise<number> {
  const split = await surface.getByTestId("session-window-split").boundingBox();
  const slot = await surface.getByTestId("session-extension-panel-slot").boundingBox();
  if (!split || !slot || split.width === 0) return 0;
  return slot.width / split.width;
}

async function storedRegion(page: Page, sessionId: string): Promise<StoredRightRegion | null> {
  return page.evaluate(
    ({ key, id }) => {
      const raw = window.localStorage.getItem(key);
      if (!raw) return null;
      const parsed = JSON.parse(raw) as {
        context?: { bySession?: Record<string, unknown> };
        bySession?: Record<string, unknown>;
      };
      const bySession = parsed.context?.bySession ?? parsed.bySession;
      return (bySession?.[id] as StoredRightRegion | undefined) ?? null;
    },
    { key: rightRegionKey, id: sessionId }
  );
}

/** The panel is open on Details at `share` of the split. */
async function expectPanelOnDetails(surface: Locator, share: number) {
  const slot = surface.getByTestId("session-extension-panel-slot");
  await expect(slot).toHaveAttribute("data-panel", panelId);
  const tabs = slot.getByRole("tablist", { name: `${panelTitle} views` });
  await expect(tabs.getByRole("tab", { name: "Details" })).toHaveAttribute("aria-selected", "true");
  await expect(slot.getByText("Details body")).toBeVisible();
  await expect.poll(async () => Math.abs((await panelShare(surface)) - share)).toBeLessThan(0.01);
}

test("E2E-004: an extension panel trades the right region with Review, keeps its size and tab across windows and reloads, and shows a crash band when its process stops", async ({
  page,
  browserArtifacts,
  runtime,
}) => {
  test.setTimeout(600_000);
  const paths = requireLaunchPaths(runtime);
  const root = await mkdtemp(path.join(os.tmpdir(), "compozy-session-panel-e2e-"));
  try {
    await seedBranchRepository(paths.workspaceDir);
    const workspace = await resolveWorkspace(runtime);
    const sessionId = await createLiveSession(runtime, workspace.id);
    // The annotation activates the panel. The test namespace keeps the bundled swarm panel out.
    const seeded = await seedSessionsBoard(runtime, {
      workspaceId: workspace.id,
      agentName,
      prefix: "sess-e2e004",
      annotationNamespace,
      annotateSession: sessionId,
    });
    expect(seeded.annotated).toBe(sessionId);
    await installPanelExtension(runtime, root);
    await expect
      .poll(async () => {
        const { panels } = await runtime.requestJSON<{
          panels: Array<{ id: string; healthy: boolean }>;
        }>(`/api/workspaces/${workspace.id}/sessions/${sessionId}/panels`);
        return panels.find(panel => panel.id === panelId)?.healthy ?? false;
      })
      .toBe(true);

    await reloadDaemonServedPage(page, runtime, "/", { readyTestId: "os-desktop" });
    await ensureProjectWorkspace(page, runtime);
    const first = await openSessionWindow(
      page,
      runtime,
      workspace.id,
      sessionId,
      "e2e-panel-first"
    );
    const toggle = first.getByTestId(`session-panel-toggle-${panelId}`);
    const reviewToggle = first.getByTestId("session-review-toggle");
    const review = first.getByTestId("session-review-panel");
    const slot = first.getByTestId("session-extension-panel-slot");

    await test.step("the toggle shows for the annotated session", async () => {
      await expect(toggle).toBeVisible();
      await expect(toggle).toHaveAccessibleName(panelTitle);
      await expect(toggle).toHaveAttribute("aria-pressed", "false");
    });

    await test.step("Review takes a split diff mode before the panel opens", async () => {
      await reviewToggle.click();
      await expect(review).toBeVisible();
      await review.getByTestId("changes-diff-mode").click();
      await expect(review.locator("[data-slot='diff-viewer']")).toHaveAttribute(
        "data-mode",
        "split"
      );
    });

    await test.step("the panel opens in place of Review", async () => {
      await toggle.click();
      await expect(toggle).toHaveAttribute("aria-pressed", "true");
      await expect(slot).toHaveAttribute("data-panel", panelId);
      await expect(review).toHaveCount(0);
      await expect(slot.getByText("Board header")).toBeVisible();
      await expect(slot.getByText("Overview body")).toBeVisible();
      await expect(slot.getByText("Members")).toBeVisible();
      await expect(
        slot.getByRole("tablist", { name: `${panelTitle} views` }).getByRole("tab", {
          name: "Overview",
        })
      ).toHaveAttribute("aria-selected", "true");
      await browserArtifacts.captureScreenshot("session-panel-open", page);
    });

    await test.step("the Review toggle closes the panel and keeps the diff mode", async () => {
      await reviewToggle.click();
      await expect(slot).toHaveCount(0);
      await expect(toggle).toHaveAttribute("aria-pressed", "false");
      await expect(review).toBeVisible();
      await expect(review.locator("[data-slot='diff-viewer']")).toHaveAttribute(
        "data-mode",
        "split"
      );
    });

    let share = 0;
    await test.step("the reopened panel takes a new size and the Details tab", async () => {
      await toggle.click();
      await expect(review).toHaveCount(0);
      await expect(slot.getByText("Overview body")).toBeVisible();
      const before = await panelShare(first);
      const handle = first.getByLabel(`Resize ${panelTitle} panel`);
      const box = await handle.boundingBox();
      if (!box) throw new Error("the panel resize handle has no box");
      const y = box.y + box.height / 2;
      await page.mouse.move(box.x + box.width / 2, y);
      await page.mouse.down();
      await page.mouse.move(box.x + box.width / 2 - 160, y, { steps: 12 });
      await page.mouse.up();
      await expect.poll(() => panelShare(first)).toBeGreaterThan(before + 0.05);
      await slot
        .getByRole("tablist", { name: `${panelTitle} views` })
        .getByRole("tab", { name: "Details" })
        .click();
      await expect(slot.getByText("Details body")).toBeVisible();
      await expect
        .poll(async () => (await storedRegion(page, sessionId))?.tabs[panelId])
        .toBe("details");
      await expect
        .poll(async () => (await storedRegion(page, sessionId))?.sizes.extension[panelId])
        .toMatch(/%$/);
      share = await panelShare(first);
    });
    const stored = await storedRegion(page, sessionId);
    expect(stored).toMatchObject({ kind: "extension", panel: panelId });

    const second = await openSessionWindow(
      page,
      runtime,
      workspace.id,
      sessionId,
      "e2e-panel-second"
    );
    await test.step("a second window shows the panel at the same size and tab", async () => {
      await expectPanelOnDetails(second, share);
      await browserArtifacts.captureScreenshot("session-panel-second-window", page);
    });

    await test.step("a reload keeps the panel, its size and its tab", async () => {
      await page.reload({ waitUntil: "domcontentloaded" });
      const reloaded = await activateWindow(page, "e2e-panel-second");
      await expectPanelOnDetails(reloaded, share);
      expect((await storedRegion(page, sessionId))?.sizes.extension[panelId]).toBe(
        stored?.sizes.extension[panelId]
      );
    });

    await test.step("a stopped extension process shows the crash band with Retry", async () => {
      await runBrowserRuntimeCLIJSON(runtime, ["tool", "invoke", crashToolId, "--input", "{}"]);
      const band = second.getByTestId("session-panel-crash-band");
      // The host tries to reopen three times before it reads the panel as crashed.
      await expect(band).toBeVisible({ timeout: 90_000 });
      await expect(band.getByTestId("session-panel-retry")).toBeVisible();
      // The last good tree stays under the band.
      await expect(
        second.getByTestId("session-extension-panel-slot").getByText("Details body")
      ).toBeVisible();
      await browserArtifacts.captureScreenshot("session-panel-crash-band", page);
    });

    await test.step("the transcript still accepts a prompt", async () => {
      const composer = second.getByRole("textbox", { name: "Session prompt" });
      await composer.click();
      await composer.pressSequentially("summarize the edits");
      await composer.press("Enter");
      await expect(second.getByTestId("user-message-bubble").last()).toContainText(
        "summarize the edits"
      );
      await expect(second.getByText("Updated src/b.go.")).toBeVisible({ timeout: 60_000 });
      await expect(second.getByTestId("session-panel-crash-band")).toBeVisible();
    });
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});
