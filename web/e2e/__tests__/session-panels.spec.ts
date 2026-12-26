import { execFile } from "node:child_process";
import { randomUUID } from "node:crypto";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { Locator, Page, Response } from "@playwright/test";

import { reloadDaemonServedPage } from "../fixtures/navigation";
import { openSessionsCatalog, setGlobalScope } from "../fixtures/os-navigation";
import type { BrowserRuntime, RuntimePaths, WorkspacePayload } from "../fixtures/runtime";
import { runBrowserRuntimeCLIJSON } from "../fixtures/scenario-contracts";
import { sessionClarifySelectors } from "../fixtures/selectors";
import { seedSessionsBoard } from "../fixtures/sessions-board";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace } from "../fixtures/workspace";

import { specCyclePanelTree } from "@/systems/session-panels/mocks/panel-spec-cycle-tree";

// Invariant: an extension panel activated by the session's annotation shares the session's right
// region with Review. Review and the panel exclude each other without changing Review's diff mode.
// The panel's size and root tab are per session: a second window and a reload show the same
// state. A stopped extension process turns the panel into a crash band with Retry, and the
// transcript still takes a prompt (E2E-004). All projects can reopen the panel, with the daemon
// still rejecting an attachment issued for the global desktop as proof for the panel's project.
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
async function createLiveSession(
  runtime: BrowserRuntime,
  workspaceId: string,
  agent = agentName,
  name = "Panel lead"
): Promise<string> {
  const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agent, name, workspace: workspaceId }),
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

interface PanelExtensionSource {
  name: string;
  main: string;
  /** Extra files beside main.go, such as an embedded panel tree. */
  files?: Record<string, string>;
}

async function installPanelExtension(
  runtime: BrowserRuntime,
  root: string,
  source: PanelExtensionSource = { name: extensionName, main: panelExtensionSource }
) {
  const sourceDir = path.join(root, source.name);
  await mkdir(sourceDir, { recursive: true });
  await writeFile(
    path.join(sourceDir, "go.mod"),
    `module example.com/${source.name}

go 1.26.4

require github.com/compozy/compozy/sdk/go v0.0.0

replace github.com/compozy/compozy/sdk/go => ${path.join(repoRoot, "sdk", "go")}
`
  );
  await writeFile(path.join(sourceDir, "main.go"), source.main);
  for (const [file, content] of Object.entries(source.files ?? {})) {
    await writeFile(path.join(sourceDir, file), content);
  }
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
            `/api/extensions/${source.name}`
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
  windowId: string,
  agent = agentName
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
            pathname: `/agents/${encodeURIComponent(agent)}/sessions/${encodeURIComponent(sessionId)}`,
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

/** The head Extension panels menu trigger of a session window. */
function panelsMenu(scope: Page | Locator): Locator {
  return scope.getByTestId("session-panels-menu");
}

/** Opens the head Extension panels menu and returns the row of `id`. The menu renders in a portal. */
async function panelRow(scope: Page | Locator, id: string): Promise<Locator> {
  await panelsMenu(scope).click();
  const page = "keyboard" in scope ? scope : scope.page();
  const row = page.getByTestId(`session-panel-toggle-${id}`);
  await expect(row).toBeVisible();
  return row;
}

/** Selects the row of `id` in the head menu: a closed panel opens, the open panel closes. */
async function togglePanel(scope: Page | Locator, id: string): Promise<void> {
  await (await panelRow(scope, id)).click();
}

/** Observe each server replay before the click can open the socket. Never record the stream token. */
function observePanelReplays(page: Page) {
  const views = new Set<string>();
  page.on("websocket", socket => {
    const match = /^\/api\/cmd-palette\/view-sessions\/([^/]+)\/stream$/u.exec(
      new URL(socket.url()).pathname
    );
    if (!match?.[1]) return;
    const view = decodeURIComponent(match[1]);
    socket.on("framereceived", ({ payload }) => {
      if (typeof payload !== "string") return;
      if (/^event: cmd_palette\.view\.frame$/mu.test(payload) && /^data: /mu.test(payload)) {
        views.add(view);
      }
    });
  });
  return (view: string) => expect.poll(() => views.has(view)).toBe(true);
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
    const toggle = panelsMenu(first);
    const selectChanges = async () => {
      await first.getByTestId("session-actions-trigger").click();
      await page
        .getByRole("menu", { name: "Session actions" })
        .getByTestId("session-review-toggle")
        .click();
    };
    const review = first.getByTestId("session-review-panel");
    const slot = first.getByTestId("session-extension-panel-slot");

    await test.step("the panels menu lists the panel of the annotated session", async () => {
      await expect(toggle).toBeVisible();
      await expect(toggle).toHaveAttribute("aria-pressed", "false");
      const row = await panelRow(first, panelId);
      await expect(row).toHaveAccessibleName(panelTitle);
      await expect(row).toHaveAttribute("aria-checked", "false");
      await page.keyboard.press("Escape");
      await expect(row).toHaveCount(0);
    });

    await test.step("Review takes a split diff mode before the panel opens", async () => {
      await selectChanges();
      await expect(review).toBeVisible();
      await review.getByTestId("changes-diff-mode").click();
      await expect(review.locator("[data-slot='diff-viewer']")).toHaveAttribute(
        "data-mode",
        "split"
      );
    });

    await test.step("the panel opens in place of Review", async () => {
      await togglePanel(first, panelId);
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
      await selectChanges();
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
      await togglePanel(first, panelId);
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

    const expectPanelReplay = observePanelReplays(page);
    const panelOpenPath = `/api/workspaces/${workspace.id}/sessions/${sessionId}/panels/${panelId}/open`;
    const workspaceRegistrationPath = `/api/workspaces/${workspace.id}/window-manager/clients`;
    const isPanelOpen = (response: Response) =>
      new URL(response.url()).pathname === panelOpenPath && response.request().method() === "POST";

    await test.step("the project panel reopens from the All projects desktop", async () => {
      await togglePanel(second, panelId);
      const globalRegistration = page.waitForResponse(
        response =>
          new URL(response.url()).pathname === "/api/workspaces/global/window-manager/clients" &&
          response.request().method() === "POST" &&
          response.status() === 201
      );
      await setGlobalScope(page, true);
      const { attachment_token: globalToken } = await (await globalRegistration).json();
      const wrongScope = await page.request.post(runtime.url(panelOpenPath), {
        data: { attachment_token: globalToken },
      });
      expect(wrongScope.status()).toBe(401);
      expect(await wrongScope.json()).toMatchObject({
        error: { code: "attachment_token_invalid" },
      });
      const wrongPartition = await page.request.post(runtime.url(panelOpenPath), {
        data: { attachment_token: globalToken },
        headers: { "X-Compozy-Client-Workspace": workspace.id },
      });
      expect(wrongPartition.status()).toBe(401);
      expect(await wrongPartition.json()).toMatchObject({
        error: { code: "attachment_token_invalid" },
      });

      const catalog = await openSessionsCatalog(page);
      await catalog.getByTestId(`os-sessions-modal-session-${sessionId}`).first().click();
      await expect(catalog).toBeHidden();
      const globalSlot = page.getByTestId("session-extension-panel-slot");
      const firstOpen = page.waitForResponse(isPanelOpen);
      await togglePanel(page, panelId);
      const firstResponse = await firstOpen;
      expect(firstResponse.status()).toBe(201);
      expect(firstResponse.request().headers()["x-compozy-client-workspace"]).toBe("global");
      await expectPanelReplay((await firstResponse.json()).view_session);
      await expect(globalSlot.getByText("Details body")).toBeVisible();

      await togglePanel(page, panelId);
      await expect(globalSlot).toHaveCount(0);

      await togglePanel(page, panelId);
      await expect(globalSlot.getByText("Details body")).toBeVisible();
      await expect(page.getByTestId("os-global-scope-toggle")).toHaveAttribute(
        "aria-pressed",
        "true"
      );
    });

    await test.step("a rotated project attachment recovers automatically on reopen", async () => {
      const registration = page.waitForResponse(
        response =>
          new URL(response.url()).pathname === workspaceRegistrationPath &&
          response.request().method() === "POST" &&
          response.status() === 201
      );
      await setGlobalScope(page, false);
      await activateWindow(page, "e2e-panel-second");
      await expectPanelOnDetails(second, share);
      const response = await registration;
      const { client_id: clientId } = await response.json();
      await togglePanel(second, panelId);
      await expect(second.getByTestId("session-extension-panel-slot")).toHaveCount(0);
      await runtime.requestJSON(workspaceRegistrationPath + new URL(response.url()).search, {
        method: "POST",
        body: JSON.stringify({ workspace_id: workspace.id, client_id: clientId, kind: "browser" }),
      });

      const rejected = page.waitForResponse(isPanelOpen);
      const recovered = page.waitForResponse(
        response => isPanelOpen(response) && response.status() === 201
      );
      await togglePanel(second, panelId);
      const refusal = await rejected;
      expect(refusal.status()).toBe(401);
      expect(await refusal.json()).toMatchObject({ error: { code: "attachment_token_invalid" } });
      const reopened = await recovered;
      await expectPanelOnDetails(second, share);

      // Rotate again with the pane open. A stale event must recover without a toggle.
      await runtime.requestJSON(workspaceRegistrationPath + new URL(response.url()).search, {
        method: "POST",
        body: JSON.stringify({ workspace_id: workspace.id, client_id: clientId, kind: "browser" }),
      });
      const issued = (await reopened.json()).view_session;
      const isVisibility = (candidate: Response) => {
        const request = candidate.request();
        return (
          request.method() === "POST" &&
          /^\/api\/cmd-palette\/view-sessions\/[^/]+\/events$/.test(
            new URL(candidate.url()).pathname
          ) &&
          request.postDataJSON()?.handler === "visibility"
        );
      };
      const refusedEvent = page.waitForResponse(
        candidate =>
          isVisibility(candidate) && candidate.url().includes(issued) && candidate.status() === 403
      );
      const hostId = reopened.request().postDataJSON().host_id;
      const repaired = page.waitForResponse(
        candidate =>
          isPanelOpen(candidate) &&
          candidate.status() === 201 &&
          candidate.request().postDataJSON().host_id === hostId
      );
      await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
      expect(await (await refusedEvent).json()).toMatchObject({ error: "session_forbidden" });
      const fresh = (await (await repaired).json()).view_session;
      expect(fresh).not.toBe(issued);
      await expectPanelReplay(fresh);
      const accepted = page.waitForResponse(
        candidate =>
          isVisibility(candidate) && candidate.url().includes(fresh) && candidate.status() === 202
      );
      await expectPanelOnDetails(second, share);
      await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
      await accepted;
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

// Invariant: a panel built from the rich visualization kinds opens in the session window, and
// every kind draws with its production renderer, not its fallback. Each tab shows one visible
// fact per kind from the shared spec-cycle fixture tree.
// Owner: panel host + block registry against a real daemon (tree validation, capability
// negotiation) and a real Go extension. Per-kind props and interaction are owned by Vitest.
const vizExtensionName = "panel-viz-e2e";
const vizPanelTitle = "Spec cycle";
const vizPanelId = `ext.${vizExtensionName}.spec`;

// The panel tree is the web fixture, serialized beside main.go and embedded at build time.
const vizExtensionSource = `package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"

	compozysdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

//go:embed tree.json
var treeJSON []byte

func main() {
	extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
		Name:        "${vizExtensionName}",
		Version:     "0.1.0",
		Description: "Visualization panel E2E fixture",
		Subprocess:  compozysdk.DescribeSubprocess{Command: "./bin"},
		Resources: compozysdk.DescribeResources{SessionPanels: []contracts.SessionPanelManifest{{
			ID: "spec", Title: "${vizPanelTitle}", Icon: "activity", Program: true,
			Activation: &contracts.PanelActivation{Annotation: contracts.PanelAnnotationMatch{
				Namespace: "${vizExtensionName}", Kinds: []string{"lead"},
			}},
			Source: contracts.PanelSource{Tool: "ext__${vizExtensionName.replaceAll("-", "_")}__panel_read"},
		}}},
	})
	must(compozysdk.Tool[compozysdk.PanelReadRequest](extension, "panel_read", compozysdk.ToolOptions{
		Description: "Read the visualization panel",
		ReadOnly:    true,
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, compozysdk.ToolRequest[compozysdk.PanelReadRequest]) (compozysdk.ToolResult, error) {
		tree, err := specTree()
		if err != nil {
			return compozysdk.ToolResult{}, err
		}
		return compozysdk.StructuredResult(contracts.PanelSourceResult{Tree: &tree})
	}))
	must(extension.SessionPanel("spec", compozysdk.PanelHandlers{
		Open: func(context.Context, compozysdk.PanelOpenRequest) (compozysdk.Panel, error) {
			return specTree()
		},
	}))
	must(extension.Run(context.Background()))
}

func specTree() (contracts.Panel, error) {
	var tree contracts.Panel
	if err := json.Unmarshal(treeJSON, &tree); err != nil {
		return contracts.Panel{}, fmt.Errorf("decode panel tree: %w", err)
	}
	return tree, nil
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`;

test("a panel of rich visualization blocks draws every kind with its production renderer", async ({
  page,
  browserArtifacts,
  runtime,
}) => {
  test.setTimeout(600_000);
  const paths = requireLaunchPaths(runtime);
  const root = await mkdtemp(path.join(os.tmpdir(), "compozy-session-panel-viz-e2e-"));
  try {
    await seedBranchRepository(paths.workspaceDir);
    const workspace = await resolveWorkspace(runtime);
    const sessionId = await createLiveSession(runtime, workspace.id, agentName, "Spec lead");
    await seedSessionsBoard(runtime, {
      workspaceId: workspace.id,
      agentName,
      prefix: "sess-e2eviz",
      annotationNamespace: vizExtensionName,
      annotateSession: sessionId,
    });
    await installPanelExtension(runtime, root, {
      name: vizExtensionName,
      main: vizExtensionSource,
      files: { "tree.json": JSON.stringify(specCyclePanelTree()) },
    });
    await expect
      .poll(async () => {
        const { panels } = await runtime.requestJSON<{
          panels: Array<{ id: string; healthy: boolean }>;
        }>(`/api/workspaces/${workspace.id}/sessions/${sessionId}/panels`);
        return panels.find(panel => panel.id === vizPanelId)?.healthy ?? false;
      })
      .toBe(true);

    await reloadDaemonServedPage(page, runtime, "/", { readyTestId: "os-desktop" });
    await ensureProjectWorkspace(page, runtime);
    const surface = await openSessionWindow(page, runtime, workspace.id, sessionId, "e2e-viz");
    await togglePanel(surface, vizPanelId);
    const slot = surface.getByTestId("session-extension-panel-slot");
    await expect(slot).toHaveAttribute("data-panel", vizPanelId);
    const tabs = slot.getByRole("tablist", { name: `${vizPanelTitle} views` });
    const kind = (name: string) =>
      slot.locator(`[data-slot="panel-${name.replaceAll("_", "-")}-block"]`);
    const openTab = async (name: string) => {
      await tabs.getByRole("tab", { name }).click();
      await expect(tabs.getByRole("tab", { name })).toHaveAttribute("aria-selected", "true");
    };

    await test.step("Overview draws the stage track, the critical path and the usage meter", async () => {
      await expect(slot.getByText("Billing export").first()).toBeVisible();
      await expect(
        kind("stage_track").getByRole("button", { name: "Combine: In progress" })
      ).toBeVisible();
      await expect(
        kind("critical_path").getByRole("button", { name: /^S5 Async export queue runner/ })
      ).toBeVisible();
      await expect(kind("budget_meter").getByRole("list", { name: "Usage parts" })).toContainText(
        "Building"
      );
      await browserArtifacts.captureScreenshot("session-panel-viz-overview", page);
    });

    await test.step("Parts draws the dependency map", async () => {
      await openTab("Parts");
      // The producer sends the full scope in the title and the face name in short_label.
      await expect(
        kind("dag").getByRole("button", { name: /^Async export queue Backend/ })
      ).toBeVisible();
    });

    await test.step("Activity draws the lanes and the history", async () => {
      await openTab("Activity");
      await expect(kind("lanes")).toContainText("Conductor");
      await expect(kind("activity_log")).toContainText("sent back for a fix");
    });

    await test.step("Integration draws the branch graph and the file overlaps", async () => {
      await openTab("Integration");
      await expect(
        kind("branch_graph").getByRole("region", { name: /on feat\/billing-export$/ })
      ).toBeVisible();
      await expect(kind("conflict_matrix")).toContainText("1 conflict open");
    });

    await test.step("Review draws the findings", async () => {
      await openTab("Review");
      await expect(
        kind("findings").getByRole("button", {
          name: /Expired download links return a server error/,
        })
      ).toBeVisible();
    });

    await test.step("Delivery draws the run transit and the checks", async () => {
      await openTab("Delivery");
      await expect(
        kind("run_transit").getByRole("progressbar", {
          name: /^Combined work to Pull request #418/,
        })
      ).toBeVisible();
      await expect(
        kind("checks").getByRole("button", { name: /Web type check\s*, Failed/ })
      ).toBeVisible();
      await browserArtifacts.captureScreenshot("session-panel-viz-delivery", page);
    });
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

// Invariant: the bundled Swarm panel walks scripted swarms end to end in the lead's window, in the
// team presentation. The panel opens once on Overview. A member question shows as "needs you" on
// the toggle, the Overview tab and the List row, and the operator answers it in Overview. A message
// wakes the mentioned member. A member with a provider limit shows its cause. Pause, Resume, Stop
// turn and Retire run from the panel. A closed panel stays closed when later swarm events arrive.
// The lead row and Overview read one stored result. A swarm without an outcome shows only the facts
// that it has. An archived lead comes back from Overview, and only then the swarm can resume.
// Owner: session window right region + the bundled swarm extension against a real daemon and
// scripted acpmock agents. Block rendering is owned by the Vitest suites, swarm rules by the Go
// suites, and the native question path by the clarify suites.
test.describe("swarm panel journey", () => {
  const swarmFixturePath = path.join(
    repoRoot,
    "internal/testutil/acpmock/testdata/browser_swarm_panel_fixture.json"
  );
  // Another fixture for the full team, because its lead adds 26 members in one turn.
  const teamFixturePath = path.join(
    repoRoot,
    "internal/testutil/acpmock/testdata/browser_swarm_team_fixture.json"
  );
  const leadAgent = "swarm-e2e-lead";
  const teamLeadAgent = "swarm-team-lead";
  const memberAgent = "swarm-e2e-member";
  const objective = "Ship the API v2 endpoints";
  const swarmPanelId = "ext.swarm.swarm";
  const swarmTitle = "Swarm";

  test.use({
    // These journeys have a long limit. Without a limit for one action, a missing control uses all of it.
    actionTimeout: 30_000,
    runtimeOptions: {
      seed: {
        mockAgents: [
          { fixturePath: swarmFixturePath, fixtureAgent: leadAgent },
          { fixturePath: swarmFixturePath, fixtureAgent: memberAgent },
          { fixturePath: teamFixturePath, fixtureAgent: teamLeadAgent },
          { fixturePath: teamFixturePath, fixtureAgent: "swarm-team-member" },
        ],
      },
    },
  });

  /** One prompt through the public session API. The response streams until the turn ends. */
  async function promptSession(
    runtime: BrowserRuntime,
    workspaceId: string,
    sessionId: string,
    message: string
  ) {
    const response = await fetch(
      runtime.url(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(sessionId)}/prompt`
      ),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ idempotency_key: randomUUID(), message, message_id: randomUUID() }),
        signal: AbortSignal.timeout(120_000),
      }
    );
    if (!response.ok) {
      throw new Error(`prompt failed with ${response.status}: ${await response.text()}`);
    }
    await response.text();
  }

  /** The panel tree as the daemon reads it for one tab, as text. */
  async function readPanelTab(
    runtime: BrowserRuntime,
    workspaceId: string,
    sessionId: string,
    tab: string
  ): Promise<string> {
    const read = await runtime.requestJSON<unknown>(
      `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(sessionId)}/panels/${swarmPanelId}?tab=${tab}`
    );
    return JSON.stringify(read);
  }

  function panelTab(slot: Locator, name: string): Locator {
    return slot
      .getByRole("tablist", { name: `${swarmTitle} views` })
      .getByRole("tab", { name: new RegExp(`^${name}`) });
  }

  /** Overview shows its badge only for what waits for the operator. */
  function overviewBadge(slot: Locator): Locator {
    return panelTab(slot, "Overview").locator('[data-slot="tabs-trigger-count"]');
  }

  /** The panel can open itself while the swarm runs. The operator opens it when it did not. */
  async function ensureSwarmPanel(lead: Locator): Promise<Locator> {
    const slot = lead.getByTestId("session-extension-panel-slot");
    await expect(async () => {
      if ((await slot.count()) === 0) await togglePanel(lead, swarmPanelId);
      await expect(slot).toHaveAttribute("data-panel", swarmPanelId, { timeout: 10_000 });
    }).toPass({ timeout: 60_000 });
    return slot;
  }

  /** A lead session in its window, on a daemon whose Swarm extension is active. */
  async function openSwarmLead(
    page: Page,
    runtime: BrowserRuntime,
    windowId: string,
    agent = leadAgent
  ) {
    const workspace = await resolveWorkspace(runtime);
    const leadId = await createLiveSession(runtime, workspace.id, agent, "Swarm lead");
    await expect
      .poll(
        async () =>
          (await runtime.requestJSON<{ extension: { state: string } }>("/api/extensions/swarm"))
            .extension.state,
        { timeout: 60_000 }
      )
      .toBe("active");

    await reloadDaemonServedPage(page, runtime, "/", { readyTestId: "os-desktop" });
    await ensureProjectWorkspace(page, runtime);
    const lead = await openSessionWindow(page, runtime, workspace.id, leadId, windowId, agent);
    return { workspace, leadId, lead };
  }

  /** Drags the edge of the docked panel until the panel has `width` pixels. */
  async function resizeSwarmPanel(page: Page, lead: Locator, width: number) {
    const slot = lead.getByTestId("session-extension-panel-slot");
    const handle = await lead.getByLabel(`Resize ${swarmTitle} panel`).boundingBox();
    const panel = await slot.boundingBox();
    if (!handle || !panel) throw new Error("the Swarm panel is not docked");
    const x = handle.x + handle.width / 2;
    const y = handle.y + handle.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + panel.width - width, y, { steps: 12 });
    await page.mouse.up();
    await expect
      .poll(async () => Math.abs(((await slot.boundingBox())?.width ?? 0) - width))
      .toBeLessThan(4);
  }

  /** Presses `key` until the focus is on `target`. A target that has the focus needs no key. */
  async function pressUntilFocused(page: Page, key: string, target: string) {
    const limit = 80;
    const focused = () =>
      page.evaluate(selector => document.activeElement?.matches(selector) ?? false, target);
    for (let presses = 0; presses < limit; presses += 1) {
      if (await focused()) return;
      await page.keyboard.press(key);
    }
    expect(await focused(), `${key} reaches ${target}`).toBe(true);
  }

  // The lead row and Overview read the same stored result, and the row keeps it after a reload.
  test("swarm-ui E2E-001: the row of a delivered swarm shows its open items, and a mark in Overview changes it", async ({
    page,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(300_000);
    const windowId = "e2e-swarm-delivered";
    const { workspace, leadId, lead } = await openSwarmLead(page, runtime, windowId);
    // This lead has no member, so its row is not a thread and its summary is not a toggle.
    const leadSummary = (surface: Locator) =>
      surface.getByTestId("session-sidebar").getByTestId(`session-sidebar-group-summary-${leadId}`);

    await test.step("the row names the outcome and the items left for the operator", async () => {
      await promptSession(runtime, workspace.id, leadId, "Deliver the billing export");
      await expect(leadSummary(lead)).toContainText("Delivered · 2 left for you", {
        timeout: 60_000,
      });
    });

    const slot = await ensureSwarmPanel(lead);
    await test.step("Overview shows the result", async () => {
      const outcome = slot.getByTestId("team-outcome");
      await expect(outcome).toHaveAttribute("data-outcome", "delivered", { timeout: 60_000 });
      await expect(outcome).toContainText("The billing export writes one file for each month.");
      await expect(outcome.getByRole("link", { name: "Open the pull request" })).toHaveAttribute(
        "href",
        "https://example.com/compozy/pull/41"
      );
      await browserArtifacts.captureScreenshot("swarm-panel-delivered", page);
    });

    await test.step("a mark and a reload leave one item on the row", async () => {
      const item = slot.getByRole("checkbox", { name: "Mark as handled: Merge the pull request" });
      await item.click();
      await expect(item).toBeChecked({ timeout: 30_000 });
      await expect(leadSummary(lead)).toContainText("Delivered · 1 left for you", {
        timeout: 60_000,
      });
      await page.reload({ waitUntil: "domcontentloaded" });
      const reloaded = await activateWindow(page, windowId);
      await expect(leadSummary(reloaded)).toContainText("Delivered · 1 left for you", {
        timeout: 60_000,
      });
    });
  });

  // The old finish sends only a summary, so no outcome and no share of the work can show.
  test("swarm-ui E2E-002: a swarm that ended without an outcome shows its summary and no percentage", async ({
    page,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(300_000);
    const { workspace, leadId, lead } = await openSwarmLead(page, runtime, "e2e-swarm-old");

    await promptSession(runtime, workspace.id, leadId, "Document the refund webhook");
    for (const report of ["The changed fields are listed.", "The change notes are written."]) {
      await expect
        .poll(() => readPanelTab(runtime, workspace.id, leadId, "messages"), { timeout: 60_000 })
        .toContain(report);
    }
    await promptSession(runtime, workspace.id, leadId, "Close the documentation swarm");

    const slot = await ensureSwarmPanel(lead);
    const outcome = slot.getByTestId("team-outcome");
    await expect(outcome).toHaveAttribute("data-outcome", "none", { timeout: 60_000 });
    await expect(outcome.getByRole("heading", { name: "Finished" })).toBeVisible();
    await expect(slot.getByTestId("team-summary")).toBeVisible();
    await expect(slot.getByTestId("team-summary")).toContainText(
      "The refund webhook guide lists each changed field."
    );
    await expect(slot.getByTestId("team-result")).toContainText("2 of 2 tasks finished");
    // The charts have shares of time and of tokens. The result and the header have no share of the work.
    await expect(outcome).not.toContainText("%");
    await expect(slot.getByTestId("team-header")).not.toContainText("%");
    await browserArtifacts.captureScreenshot("swarm-panel-old-result", page);
  });

  // The program sends the turns and the messages. The session trace sends the tool calls of a turn.
  test("swarm-ui E2E-005: Activity replays the run and leads from a turn to its calls, its errors, its messages and its tokens", async ({
    page,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(300_000);
    const { workspace, leadId, lead } = await openSwarmLead(page, runtime, "e2e-swarm-activity");
    const report = "The invoice export writes one file for each month.";
    await promptSession(runtime, workspace.id, leadId, "Trace the invoice export");
    await expect
      .poll(() => readPanelTab(runtime, workspace.id, leadId, "messages"), { timeout: 60_000 })
      .toContain(report);

    const slot = await ensureSwarmPanel(lead);
    await panelTab(slot, "Activity").click();
    const activity = slot.getByTestId("team-activity");
    const show = (view: string) => activity.getByRole("button", { name: view, exact: true });
    // A turn that ended has its length in its name. An open one has only its start.
    const turn = activity.getByRole("button", { name: /^invoice, Working.*, from [\d:]+ for / });
    await expect(turn).toBeVisible({ timeout: 60_000 });

    await test.step("play moves the clock from the start of the run", async () => {
      const clock = activity.getByRole("slider");
      const moment = async () => Number(await clock.getAttribute("aria-valuenow"));
      await activity.getByRole("button", { name: "Play the run from the start" }).click();
      await activity.getByRole("button", { name: "Pause the replay" }).waitFor();
      const start = await moment();
      await expect.poll(moment, { timeout: 30_000 }).toBeGreaterThan(start);
      await activity.getByRole("button", { name: "Back to now" }).click();
      await expect(activity.getByTestId("team-activity-time")).toHaveText("Now");
    });

    await test.step("a selected turn shows its calls and its messages", async () => {
      await turn.click();
      const detail = activity.getByTestId("team-turn");
      await expect(detail.getByRole("button", { name: /export\.go.*Done/ })).toBeVisible({
        timeout: 60_000,
      });
      await expect(detail.getByRole("button", { name: /go test.*Failed/ })).toBeVisible();
      await expect(detail).toContainText("1 failed");
      await expect(detail).toContainText(report);
      await browserArtifacts.captureScreenshot("swarm-panel-activity-turn", page);
      await detail.getByRole("button", { name: "Close the turn" }).click();
      await expect(detail).toHaveCount(0);
    });

    await test.step("Trace with Errors keeps only the failed call", async () => {
      await show("Trace").click();
      await activity.getByRole("button", { name: "Errors 1" }).click();
      const lines = activity.getByRole("treeitem");
      await expect(lines.filter({ hasText: "go test" })).toHaveCount(1);
      await expect(lines.filter({ hasText: "export.go" })).toHaveCount(0);
      await browserArtifacts.captureScreenshot("swarm-panel-activity-errors", page);
    });

    await test.step("a pair on the Map shows its messages", async () => {
      await show("Map").click();
      await activity
        .getByTestId("team-pairs")
        .getByRole("button", { name: /invoice and lead/ })
        .click();
      await expect(activity.getByTestId("team-pair-messages")).toContainText(report);
      await browserArtifacts.captureScreenshot("swarm-panel-activity-pair", page);
    });

    await test.step("Tokens has the report of the member", async () => {
      await show("Tokens").click();
      const ranking = activity.getByTestId("team-token-ranking");
      await expect(ranking.getByRole("button", { name: /invoice/ })).toContainText("1.5K", {
        timeout: 60_000,
      });
      await browserArtifacts.captureScreenshot("swarm-panel-activity-tokens", page);
    });
  });

  // The member asks a question before it reads, so the test decides when "Waiting" becomes "Read".
  test("swarm-ui E2E-006: Conversation opens a long report, finds its text, and shows when a member reads the message of the operator", async ({
    page,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(300_000);
    const { workspace, leadId, lead } = await openSwarmLead(page, runtime, "e2e-swarm-talk");
    const headline = "The refund report has 121 refunds, and one of them needs a decision.";
    // Only the end of the report has this sentence, after the part that the panel sends first.
    const ending = "Refund R-121 stays quarantined until the bank answers.";
    await promptSession(runtime, workspace.id, leadId, "Check the refunds of March");
    await expect
      .poll(() => readPanelTab(runtime, workspace.id, leadId, "messages"), { timeout: 60_000 })
      .toContain(headline);

    const slot = await ensureSwarmPanel(lead);
    await panelTab(slot, "Conversation").click();
    const talk = slot.getByTestId("team-conversation");
    const messages = talk.getByRole("feed").locator("[data-message]");
    const report = messages.filter({ hasText: headline });
    // The report is the only highlight. The brief of the lead is in a row of notes.
    const notes = talk.getByTestId("team-notes");

    await test.step("a long report opens with its complete text", async () => {
      await report.getByRole("button", { name: "Read the full report" }).click({ timeout: 60_000 });
      const reader = talk.getByTestId("team-message-reader");
      await expect(reader).toContainText(ending, { timeout: 60_000 });
      await browserArtifacts.captureScreenshot("swarm-panel-long-report", page);
      await page.keyboard.press("Escape");
      await expect(reader).toHaveCount(0);
    });

    await test.step("the search finds a word at the end of the report", async () => {
      await talk.getByRole("button", { name: "Search messages" }).click();
      await talk.getByRole("searchbox", { name: "Search messages" }).fill("quarantined");
      await expect(talk.getByText("1 message", { exact: true })).toBeVisible({ timeout: 30_000 });
      await expect(messages).toHaveCount(1);
      await expect(report).toBeVisible();
      await expect(notes).toHaveCount(0);
      await talk.getByRole("button", { name: "Close search" }).click();
      await expect(notes.first()).toBeVisible();
    });

    const sent = messages.filter({ hasText: "@s1 status?" });
    await test.step("a message to a member waits for it", async () => {
      const field = talk.getByRole("textbox", { name: /^Message the swarm/ });
      await field.fill("@s1 status?");
      await field.press("Enter");
      await expect(sent.locator('[data-receipt="waiting"]')).toHaveText("Waiting: s1", {
        timeout: 60_000,
      });
      await expect(field).toHaveValue("");
      await browserArtifacts.captureScreenshot("swarm-panel-message-waiting", page);
    });

    await test.step("the message wakes the member, and its read shows on the message", async () => {
      await panelTab(slot, "Overview").click();
      const needs = slot.getByTestId("team-needs");
      const question = needs.getByText("Which bank does s1 ask first?").first();
      await expect(question).toBeVisible({ timeout: 60_000 });
      const askUI = sessionClarifySelectors(needs);
      await askUI.choice(1).click();
      await askUI.submit.click();
      await expect(question).toHaveCount(0, { timeout: 60_000 });
      await panelTab(slot, "Conversation").click();
      await expect(sent.locator('[data-receipt="read"]')).toHaveText("Read by s1", {
        timeout: 60_000,
      });
      await browserArtifacts.captureScreenshot("swarm-panel-message-read", page);
    });
  });

  // Only the Web can bring the lead back, and the program accepts "Resume" only after that.
  test("swarm-ui E2E-010: the operator brings an archived lead back from Overview and resumes the swarm", async ({
    page,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(300_000);
    const { workspace, leadId, lead } = await openSwarmLead(page, runtime, "e2e-swarm-archived");
    await promptSession(runtime, workspace.id, leadId, "Watch the release");
    const working = await ensureSwarmPanel(lead);
    await expect(working.getByTestId("team-now")).toContainText("watcher", { timeout: 60_000 });
    await expect(working.getByRole("button", { name: "Pause the swarm" })).toBeVisible();

    // An archive takes the session out of its open window. An archived session that the operator opens stays.
    const archived = await test.step("the archive empties the window of the lead", async () => {
      await runtime.requestJSON(
        `/api/workspaces/${encodeURIComponent(workspace.id)}/sessions/${encodeURIComponent(leadId)}/archive?stop=true`,
        { method: "POST" }
      );
      await expect(lead.getByTestId("session-window-empty")).toBeVisible({ timeout: 60_000 });
      return openSessionWindow(
        page,
        runtime,
        workspace.id,
        leadId,
        "e2e-swarm-archived-again",
        leadAgent
      );
    });
    const slot = await ensureSwarmPanel(archived);
    const pause = slot.getByRole("button", { name: "Pause the swarm" });
    const resume = slot.getByRole("button", { name: "Resume the swarm" });

    await test.step("the archived lead shows the cause and no Resume", async () => {
      await expect(slot.getByTestId("team-sentence")).toHaveText("The lead session is archived.", {
        timeout: 60_000,
      });
      await expect(resume).toHaveCount(0);
      await expect(pause).toHaveCount(0);
      await browserArtifacts.captureScreenshot("swarm-panel-archived-lead", page);
    });

    await test.step("Bring the lead back, then Resume", async () => {
      await slot
        .getByTestId("team-needs")
        .getByRole("button", { name: "Bring the lead back" })
        .click();
      await expect(resume).toBeVisible({ timeout: 60_000 });
      await expect(slot.getByTestId("team-needs")).toHaveCount(0);
      await resume.click();
      await expect(pause).toBeVisible({ timeout: 60_000 });
      await expect(resume).toHaveCount(0);
    });
  });

  // The panel must hold a full team at each width, and only a chart may have its own scroll.
  // The member view covers its tab. The tab keeps its layout, its selection and the focus behind it.
  test("swarm-ui E2E-007: a member opens from Team and from Activity, changes its model, and Back returns to the same place", async ({
    page,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(300_000);
    const name = "watcher";
    // The second column shows the turn beside the chart, so the lane of the member stays free.
    await page.setViewportSize({ width: 2000, height: 1000 });
    const { workspace, leadId, lead } = await openSwarmLead(page, runtime, "e2e-swarm-member");
    await promptSession(runtime, workspace.id, leadId, "Watch the release");
    const slot = await ensureSwarmPanel(lead);
    await resizeSwarmPanel(page, lead, 1180);
    const member = slot.getByTestId("team-member");

    /** The program accepts the action only when it finds the form behind the open tab. */
    const saveModel = async () => {
      await member.getByRole("button", { name: /^Details/ }).click();
      const saved = page.waitForResponse(
        response =>
          response.request().method() === "POST" &&
          response.url().includes(`/panels/${swarmPanelId}/actions`)
      );
      await member.getByRole("button", { name: "Save model" }).click();
      const response = await saved;
      expect(response.ok(), await response.text()).toBe(true);
      await expect(member.getByRole("alert")).toHaveCount(0);
    };

    /** The draft must start with the name, because a message without a name goes to the lead. */
    const writeToMember = async () => {
      await member.getByRole("button", { name: "Message", exact: true }).click();
      await expect(member).toHaveCount(0);
      const field = slot.getByTestId("team-composer").getByRole("textbox");
      await expect(field).toHaveValue(`@${name} `, { timeout: 60_000 });
      await expect(field).toBeFocused();
    };

    await test.step("Timeline in Team shows the lanes before Activity opens", async () => {
      await panelTab(slot, "Team").click();
      const team = slot.getByTestId("team-members");
      await team.getByRole("button", { name: "Timeline", exact: true }).click({ timeout: 60_000 });
      for (const lane of ["lead", name]) {
        await expect(
          team.locator(`[data-member="${lane}"] [data-slot="run-timeline-strip"]`)
        ).toBeVisible({ timeout: 60_000 });
      }
      await browserArtifacts.captureScreenshot("swarm-panel-team-timeline", page);
    });

    await test.step("from Team", async () => {
      const timeline = slot.getByTestId("team-timeline");
      const opener = timeline.getByRole("button", { name, exact: true });
      await opener.click();
      await expect(member.getByRole("heading", { name, exact: true })).toBeVisible();
      await expect(timeline).toBeHidden();
      await saveModel();
      await browserArtifacts.captureScreenshot("swarm-panel-member-model", page);
      await member.getByRole("button", { name: "Back to Team" }).click();
      await expect(member).toHaveCount(0);
      await expect(timeline).toBeVisible();
      await expect(opener).toBeFocused();
      await opener.click();
      await writeToMember();
    });

    await test.step("from Activity", async () => {
      await panelTab(slot, "Activity").click();
      const activity = slot.getByTestId("team-activity");
      await activity
        .getByRole("button", { name: new RegExp(`^${name}, Working.*, since [\\d:]+$`) })
        .click({ timeout: 60_000 });
      const turn = activity.getByTestId("team-turn");
      await expect(turn).toBeVisible();
      const opener = activity
        .locator('[data-slot="run-timeline"]')
        .getByRole("button", { name, exact: true });
      await opener.click();
      await expect(member.getByRole("heading", { name, exact: true })).toBeVisible();
      await expect(activity).toBeHidden();
      await saveModel();
      await member.getByRole("button", { name: "Back to Activity" }).click();
      await expect(member).toHaveCount(0);
      await expect(turn).toBeVisible();
      await expect(opener).toBeFocused();
      await opener.click();
      await writeToMember();
    });
  });

  test("swarm-ui E2E-008: a team of 26 members fits the panel at 360, 560 and 1,180 px", async ({
    page,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(600_000);
    // A name has at most 32 characters, and at 560 px two cards stand side by side.
    const longestName = "s4-media-journal-moving-pictures";
    const tabs = [
      { name: "Overview", content: '[data-testid="team-overview"]' },
      { name: "Activity", content: '[data-testid="team-activity"] [data-slot="run-timeline"]' },
      { name: "Conversation", content: '[data-testid="team-conversation"]' },
      { name: "Team", content: '[data-testid="team-members"]' },
    ];
    // A docked panel of 1,180 px takes at most 75% of the window.
    await page.setViewportSize({ width: 2000, height: 1000 });
    const { workspace, leadId, lead } = await openSwarmLead(
      page,
      runtime,
      "e2e-swarm-team",
      teamLeadAgent
    );
    await promptSession(runtime, workspace.id, leadId, "Build the media library");
    await ensureSwarmPanel(lead);
    // Below 900 px the panel is a drawer outside the window, so the page owns the locator.
    const slot = page.getByTestId("session-extension-panel-slot");

    const expectFit = async (width: number) => {
      for (const tab of tabs) {
        await panelTab(slot, tab.name).click();
        await expect(slot.locator(tab.content)).toBeVisible({ timeout: 60_000 });
        await expect
          .poll(
            () =>
              slot
                .locator('[data-slot="session-panel-body"]')
                .evaluate(body => body.scrollWidth - body.clientWidth),
            { message: `${tab.name} does not scroll sideways at ${width} px` }
          )
          .toBeLessThanOrEqual(0);
        await browserArtifacts.captureScreenshot(
          `swarm-panel-26-${tab.name.toLowerCase()}-${width}`,
          page
        );
      }
      const name = slot
        .getByTestId("team-members")
        .getByRole("button", { name: longestName, exact: true });
      await name.scrollIntoViewIfNeeded();
      await expect(name).toBeVisible();
      expect(
        await name.evaluate(element => element.scrollWidth - element.clientWidth),
        `${longestName} is complete at ${width} px`
      ).toBeLessThanOrEqual(0);
    };

    await test.step("six of the 26 tasks are finished, and 20 members are in the team", async () => {
      await expect(slot.getByTestId("team-progress")).toContainText("6 of 26 tasks finished", {
        timeout: 180_000,
      });
      await panelTab(slot, "Team").click();
      await expect(slot.getByTestId("team-members")).toContainText("20 members", {
        timeout: 60_000,
      });
    });
    for (const width of [1180, 560]) {
      await test.step(`the docked panel at ${width} px`, async () => {
        await resizeSwarmPanel(page, lead, width);
        await expectFit(width);
      });
    }
    await test.step("the drawer at 360 px", async () => {
      await page.setViewportSize({ width: 360, height: 900 });
      await expect
        .poll(async () => (await slot.boundingBox())?.width ?? Number.POSITIVE_INFINITY)
        .toBeLessThanOrEqual(360);
      await expectFit(360);
    });
  });

  // The roving focus of the chart and the tab row must reach each item without a pointer.
  test("swarm-ui E2E-009: the keyboard reaches a turn, a message and a member, and a new language keeps the view", async ({
    page,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(300_000);
    const tabRow = '[data-slot="session-panel-tabs"] [role="tab"]';
    // The second column shows the message beside the chart.
    await page.setViewportSize({ width: 2000, height: 1000 });
    const { workspace, leadId, lead } = await openSwarmLead(page, runtime, "e2e-swarm-keyboard");
    await promptSession(runtime, workspace.id, leadId, "Document the refund webhook");
    await expect
      .poll(() => readPanelTab(runtime, workspace.id, leadId, "messages"), { timeout: 60_000 })
      .toContain("The changed fields are listed.");
    const slot = await ensureSwarmPanel(lead);
    await resizeSwarmPanel(page, lead, 1180);

    await test.step("a turn", async () => {
      await panelTab(slot, "Overview").focus();
      await page.keyboard.press("ArrowRight");
      await expect(panelTab(slot, "Activity")).toHaveAttribute("aria-selected", "true");
      await expect(slot.locator('[data-stop^="span:"]').first()).toBeVisible({ timeout: 60_000 });
      await pressUntilFocused(page, "Tab", '[data-stop^="span:"]');
      await page.keyboard.press("Enter");
      await expect(slot.getByTestId("team-turn")).toBeVisible();
    });

    // The keys find a message in the upper one of its two lanes, and each message here has the lead.
    await test.step("the next lane, then a message of the lead", async () => {
      await pressUntilFocused(page, "ArrowDown", '[data-stop^="span:"][aria-label^="fields,"]');
      await page.keyboard.press("ArrowUp");
      await page.keyboard.press("End");
      await pressUntilFocused(page, "ArrowLeft", '[data-stop^="edge:"]');
      await page.keyboard.press("Enter");
      await expect(slot.getByTestId("team-message")).toBeVisible();
      await browserArtifacts.captureScreenshot("swarm-panel-keyboard-message", page);
    });

    const member = slot.getByTestId("team-member");
    await test.step("a member", async () => {
      await pressUntilFocused(page, "Shift+Tab", tabRow);
      await page.keyboard.press("End");
      await expect(panelTab(slot, "Team")).toHaveAttribute("aria-selected", "true");
      const fold = '[data-testid="team-members"] button[aria-expanded="false"]';
      await expect(slot.locator(fold)).toBeVisible({ timeout: 60_000 });
      await pressUntilFocused(page, "Tab", fold);
      await page.keyboard.press("Enter");
      await pressUntilFocused(page, "Tab", '[data-member="fields"] button');
      await page.keyboard.press("Enter");
      await expect(member.getByRole("heading", { name: "fields", exact: true })).toBeVisible();
    });

    await test.step("Portuguese titles, with the same member open", async () => {
      await page.locator('[data-slot="os-rail-language"]').click();
      await page.getByRole("option", { name: "Português (Brasil)", exact: true }).click();
      for (const title of ["Visão geral", "Atividade", "Conversa", "Equipe"]) {
        await expect(slot.getByRole("tab", { name: new RegExp(`^${title}`) })).toBeVisible({
          timeout: 30_000,
        });
      }
      await expect(slot.getByRole("tab", { name: /^Equipe/ })).toHaveAttribute(
        "aria-selected",
        "true"
      );
      await expect(member.getByRole("heading", { name: "fields", exact: true })).toBeVisible();
      await browserArtifacts.captureScreenshot("swarm-panel-portuguese", page);
    });
  });

  test("swarm-ui E2E-004: a scripted swarm runs from the Swarm panel: needs-you answer, provider limit, message, pause, stop turn and retire", async ({
    page,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(600_000);
    const { workspace, leadId, lead } = await openSwarmLead(page, runtime, "e2e-swarm-lead");
    const toggle = panelsMenu(lead);
    const slot = lead.getByTestId("session-extension-panel-slot");
    const leadThread = lead
      .getByTestId("session-sidebar")
      .getByTestId(`session-sidebar-thread-${leadId}`);

    await test.step("/swarm opens the Swarm panel once on Overview", async () => {
      await promptSession(runtime, workspace.id, leadId, `/swarm ${objective}`);
      await expect(slot).toHaveAttribute("data-panel", swarmPanelId, { timeout: 60_000 });
      await expect(toggle).toHaveAttribute("aria-pressed", "true");
      await expect(panelTab(slot, "Overview")).toHaveAttribute("aria-selected", "true");
      await expect(slot.getByTestId("team-header")).toContainText("API v2");
    });

    const needs = slot.getByTestId("team-needs");
    await test.step("a member question shows as 1 needs you on the toggle, Overview and List row", async () => {
      await expect(needs.locator('[data-testid^="team-need-"]')).toHaveCount(1, {
        timeout: 60_000,
      });
      await expect(needs).toContainText("Which API version should api target?");
      await expect(toggle).toHaveAttribute("data-attention", "true", { timeout: 30_000 });
      const row = await panelRow(lead, swarmPanelId);
      await expect(row).toHaveAccessibleName(`${swarmTitle}, 1, needs you`);
      await page.keyboard.press("Escape");
      await expect(overviewBadge(slot)).toHaveText("1");
      await expect(leadThread).toContainText("1 needs you");
      await browserArtifacts.captureScreenshot("swarm-panel-needs-you", page);
    });

    await test.step("answering in Overview empties the list, and api continues", async () => {
      const askUI = sessionClarifySelectors(needs);
      await askUI.choice(1).click();
      await askUI.submit.click();
      await expect(needs).toHaveCount(0, { timeout: 60_000 });
      await expect(overviewBadge(slot)).toHaveCount(0, { timeout: 30_000 });
      await expect
        .poll(() => readPanelTab(runtime, workspace.id, leadId, "messages"), { timeout: 60_000 })
        .toContain("api continues with the chosen version");
      await expect(toggle).not.toHaveAttribute("data-attention", "true", { timeout: 30_000 });
      const row = await panelRow(lead, swarmPanelId);
      await expect(row).toHaveAccessibleName(swarmTitle);
      await page.keyboard.press("Escape");
      await expect(leadThread).not.toContainText("needs you");
    });

    // The Conversation suite owns the message that the operator sends from the panel.
    await test.step("a message wakes api", async () => {
      await promptSession(runtime, workspace.id, leadId, "Ask api to use v2");
      await expect(slot.getByTestId("team-now")).toContainText("api", { timeout: 60_000 });
      await browserArtifacts.captureScreenshot("swarm-panel-member-woken", page);
    });

    await test.step("a member with a provider limit shows its cause", async () => {
      await promptSession(runtime, workspace.id, leadId, "Add the docs member");
      const stopped = slot.getByTestId("team-need-stopped-docs");
      await expect(stopped).toContainText("docs stopped", { timeout: 60_000 });
      await expect(stopped).toContainText("The provider limited this account.");
      await expect(overviewBadge(slot)).toHaveText("1");
      await browserArtifacts.captureScreenshot("swarm-panel-provider-limit", page);
    });

    await test.step("Pause, then Resume from the header", async () => {
      const header = slot.getByTestId("team-header");
      await header.getByRole("button", { name: "Pause the swarm" }).click();
      await expect(header.getByText("Paused", { exact: true })).toBeVisible({ timeout: 30_000 });
      await header.getByRole("button", { name: "Resume the swarm" }).click();
      await expect(header.getByRole("button", { name: "Pause the swarm" })).toBeVisible({
        timeout: 30_000,
      });
      await expect(header.getByText("Paused", { exact: true })).toHaveCount(0);
    });

    await test.step("the member view: stop the turn of api, then remove api", async () => {
      await slot.getByTestId("team-now").getByRole("button", { name: "api", exact: true }).click();
      const member = slot.getByTestId("team-member");
      const more = member.getByRole("button", { name: "More actions for api" });
      await more.click();
      await page.getByRole("menuitem", { name: "Stop the turn" }).click();
      const stop = page.getByRole("dialog", { name: "Stop api's turn?" });
      await stop.getByRole("button", { name: "Stop the turn" }).click();
      await expect(stop).toHaveCount(0);
      // The program offers "Stop the turn" only while a turn runs.
      await expect(async () => {
        await more.click();
        const items = page.getByRole("menuitem");
        await expect(items.filter({ hasText: "Remove from the swarm" })).toBeVisible({
          timeout: 5_000,
        });
        const running = await items.filter({ hasText: "Stop the turn" }).count();
        if (running > 0) await page.keyboard.press("Escape");
        expect(running).toBe(0);
      }).toPass({ timeout: 60_000 });

      await page.getByRole("menuitem", { name: "Remove from the swarm" }).click();
      const retire = page.getByRole("dialog", { name: "Remove api from the swarm?" });
      await retire.getByRole("button", { name: "Remove from the swarm", exact: true }).click();
      await expect(retire).toHaveCount(0);
      await expect(member).toContainText("This member left the swarm.", { timeout: 60_000 });
      await browserArtifacts.captureScreenshot("swarm-panel-previous-member", page);
    });

    await test.step("a closed panel stays closed when later events arrive", async () => {
      await togglePanel(lead, swarmPanelId);
      await expect(slot).toHaveCount(0);
      await expect(toggle).toHaveAttribute("aria-pressed", "false");
      await promptSession(runtime, workspace.id, leadId, "Post the lead check-in");
      await expect
        .poll(() => readPanelTab(runtime, workspace.id, leadId, "messages"), { timeout: 60_000 })
        .toContain("Lead check-in after api retired");
      // The window reads the panel list again on an interval; let one read land after the event.
      await page.waitForResponse(
        response =>
          response.request().method() === "GET" &&
          response.url().includes(`/sessions/${encodeURIComponent(leadId)}/panels`),
        { timeout: 30_000 }
      );
      await expect(slot).toHaveCount(0);
      await expect(toggle).toHaveAttribute("aria-pressed", "false");
    });
  });
});
