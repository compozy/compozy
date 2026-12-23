import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createAtom } from "@xstate/store";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { Topbar, TopbarSlotProvider, UIProvider, useTopbarSlotValue } from "@compozy/ui";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import { sessionKeys } from "@/systems/session";
import { workspaceDetailOptions } from "@/systems/workspace";

import {
  closeActiveFilesTab,
  filesAppPlace,
  filesAppPlaceStorageKey,
  filesAppPlaceStore,
  requestFilesAppPlace,
} from "../../hooks/use-files-app-place";
import { filesSearchPrefsStore } from "../../hooks/use-files-search-prefs";
import { filesTreePrefsStore, filesTreeRootKey } from "../../hooks/use-files-tree-prefs";
import {
  directoryViewerTarget,
  fileViewerTarget,
  outsideViewerTarget,
  type FileViewerTarget,
} from "../../lib/file-viewer-target";
import { FilesExplorer } from "../files-explorer";
import { filesAppProjectStatus, filesSwitcherProjects } from "../../lib/files-app-roots";
import { FilesAppWindow } from "../files-app-window";

// Suite: Files OS app window (file-explorer US-002; UT-047).
// Invariant: the window never strands the operator: a gone worktree offers "Switch to project
// root", and archived projects leave the switcher while an open window says so. The explorer's
// tree keeps, finds, narrows and rereads its rows as its own blocks below state.
// Owning layer: FilesAppWindow over the workspace, worktree and files adapters. Boundary: `fetch`.
const WORKSPACE = { id: "ws_1", name: "compozy", root_dir: "/r", archived_at: null };
const ARCHIVED = {
  id: "ws_old",
  name: "legacy",
  root_dir: "/o",
  archived_at: "2026-11-01T00:00:00Z",
};

function stubDaemon(options: { archivedIds?: string[] } = {}) {
  const calls: URL[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const request = input instanceof Request ? input : new Request(String(input));
      const url = new URL(request.url);
      calls.push(url);
      if (url.pathname === "/api/workspaces") {
        const archived = url.searchParams.get("archived") === "true";
        const active = [WORKSPACE].filter(w => !options.archivedIds?.includes(w.id));
        return Response.json({
          workspaces: archived
            ? [ARCHIVED, ...[WORKSPACE].filter(w => options.archivedIds?.includes(w.id))]
            : active,
        });
      }
      if (url.pathname.endsWith("/worktrees")) {
        return Response.json({ worktrees: [], discovered: [], repo: { git_backed: true } });
      }
      if (url.pathname.endsWith("/files/content")) {
        return Response.json({
          root: { kind: "workspace", workspace_id: "ws_1", name: "compozy" },
          path: url.searchParams.get("path"),
          kind: "text",
          size: 10,
          text: "# compozy\n",
          truncated: false,
        });
      }
      if (url.pathname.endsWith("/files/entries")) {
        if (url.pathname.includes("/sessions/")) {
          return Response.json({
            root: {
              kind: "worktree",
              workspace_id: "ws_1",
              worktree_id: "wt-1",
              name: "compozy",
              branch: "feat/x",
            },
            entries: [{ name: "README.md", path: "README.md", kind: "file", size: 10 }],
            truncated: false,
          });
        }
        if (url.searchParams.get("worktree_id") === "wt-gone") {
          return Response.json(
            { code: "root_unavailable", error: "this worktree is no longer on disk" },
            { status: 409 }
          );
        }
        return Response.json({
          root: { kind: "workspace", workspace_id: "ws_1", name: "compozy", branch: "main" },
          entries: [{ name: "README.md", path: "README.md", kind: "file", size: 10 }],
          truncated: false,
        });
      }
      return new Response("not found", { status: 404 });
    })
  );
  return calls;
}

function renderWindow() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <UIProvider>
        <div style={{ height: 500 }}>
          <FilesAppWindow workspaceId="ws_1" onSwitchProject={() => {}} />
        </div>
      </UIProvider>
    </QueryClientProvider>
  );
}

function treeRow(container: HTMLElement, path: string): HTMLElement | null {
  const root = container.querySelector("file-tree-container")?.shadowRoot;
  return root?.querySelector<HTMLElement>(`[data-type="item"][data-item-path="${path}"]`) ?? null;
}

const CHECKOUT = { kind: "workspace", workspaceId: "ws_1" } as const;

/** The explorer alone over the project checkout, with a daemon that answers these listings. */
function renderExplorer(target: FileViewerTarget | null = null) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const onOpenFile = vi.fn();
  const view = render(
    <QueryClientProvider client={client}>
      <UIProvider>
        <div style={{ height: 500 }}>
          <FilesExplorer root={CHECKOUT} target={target} onOpenFile={onOpenFile} />
        </div>
      </UIProvider>
    </QueryClientProvider>
  );
  return { ...view, client, onOpenFile };
}

const directory = (path: string, extra = {}) => ({
  name: path.split("/").at(-1),
  path,
  kind: "directory",
  ...extra,
});
const file = (path: string, extra = {}) => ({
  name: path.split("/").at(-1),
  path,
  kind: "file",
  size: 1,
  ...extra,
});

/** Serves folder listings and name matches; returns the listing paths in request order. */
function stubListings(
  listings: Record<string, unknown[]>,
  matches: { path: string; kind: "directory" | "file" }[] = []
) {
  const listed: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const request = input instanceof Request ? input : new Request(String(input));
      const url = new URL(request.url);
      const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
      if (url.pathname.endsWith("/files/find")) {
        const results = matches.map(match => ({ ...match, score: 1, match_ranges: [] }));
        return Response.json({
          root,
          query: url.searchParams.get("q"),
          results,
          indexed_files: matches.length,
          index_truncated: false,
        });
      }
      if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
      const path = url.searchParams.get("path") ?? "";
      listed.push(path);
      return Response.json({ root, entries: listings[path] ?? [], truncated: false });
    })
  );
  return listed;
}

describe("FilesAppWindow", () => {
  beforeEach(() => {
    window.localStorage.clear();
    // The saved tree lives in memory too, so one test's folders must not open in the next.
    filesTreePrefsStore.trigger.changed({
      key: filesTreeRootKey(CHECKOUT),
      patch: { expanded: [], showIgnored: true },
    });
    filesAppPlaceStore.trigger.placed({
      workspaceId: "ws_1",
      place: { worktreeId: null, path: null },
    });
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  // Operator review: the window and its tab read the open file, else the project, and the
  // project and root pickers sit in the head row instead of a row of their own.
  it("Should keep Files in the head with the pickers after it and name the tab by the open file, else the project", async () => {
    const calls = stubDaemon();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    function TabLabel() {
      return <output data-testid="tab-label">{useTopbarSlotValue()?.tabLabel}</output>;
    }
    const frame = (workspaceId: string) => (
      <QueryClientProvider client={client}>
        <UIProvider>
          <TopbarSlotProvider>
            <Topbar title="Files" />
            <TabLabel />
            <div style={{ height: 500 }}>
              <FilesAppWindow
                key={workspaceId}
                workspaceId={workspaceId}
                onSwitchProject={() => {}}
              />
            </div>
          </TopbarSlotProvider>
        </UIProvider>
      </QueryClientProvider>
    );
    const view = render(frame("ws_1"));
    const title = () => screen.getByTestId("topbar-title-text");
    const tab = () => screen.getByTestId("tab-label");
    await waitFor(() => expect(tab()).toHaveTextContent("compozy"));
    expect(title()).toHaveTextContent("Files");
    const identity = view.container.querySelector('[data-slot="topbar-identity"]');
    const context = view.container.querySelector('[data-slot="topbar-context"]');
    expect(context?.querySelector('[data-testid="files-project-switcher"]')).not.toBeNull();
    expect(context?.querySelector('[data-testid="files-root-picker"]')).not.toBeNull();
    // The checkout's branch comes from the tree's own listing, so it costs no request.
    await waitFor(() =>
      expect(screen.getByTestId("files-root-picker")).toHaveTextContent(/Project root\s*main/)
    );
    expect(calls.filter(url => url.pathname.endsWith("/files/entries"))).toHaveLength(1);
    expect(
      identity!.compareDocumentPosition(context!) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();

    act(() => requestFilesAppPlace("ws_1", { worktreeId: null, path: "docs/README.md" }));
    await waitFor(() => expect(tab()).toHaveTextContent("README.md"));
    expect(tab()).not.toHaveTextContent("docs/");
    expect(title()).toHaveTextContent("Files");

    // A root switch keeps the open file, so the tab stays on it.
    act(() =>
      filesAppPlaceStore.trigger.placed({
        workspaceId: "ws_1",
        place: { worktreeId: "wt-1", path: "docs/README.md" },
      })
    );
    await waitFor(() =>
      expect(screen.getByTestId("files-root-picker")).toHaveTextContent("Worktree unavailable")
    );
    expect(tab()).toHaveTextContent("README.md");

    // Another project: its own place, so the tab falls back to that project's name.
    view.rerender(frame("ws_old"));
    await waitFor(() => expect(tab()).toHaveTextContent("legacy"));
    expect(title()).toHaveTextContent("Files");
  });

  it("Should offer Switch to project root when the worktree is gone and reload the checkout (UT-047)", async () => {
    filesAppPlaceStore.trigger.placed({
      workspaceId: "ws_1",
      place: { worktreeId: "wt-gone", path: null },
    });
    const calls = stubDaemon();
    const { container } = renderWindow();
    fireEvent.click(await screen.findByRole("button", { name: "Switch to project root" }));
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    expect(
      calls.some(
        url => url.pathname.endsWith("/files/entries") && !url.searchParams.has("worktree_id")
      )
    ).toBe(true);
    expect(
      JSON.parse(window.localStorage.getItem(filesAppPlaceStorageKey("ws_1")) ?? "{}")
    ).toEqual({
      worktreeId: null,
      path: null,
    });
  });

  it("Should drop archived projects from the switcher and mark an archived window (UT-047)", async () => {
    expect(filesSwitcherProjects([WORKSPACE, ARCHIVED] as never).map(w => w.id)).toEqual(["ws_1"]);
    expect(
      filesAppProjectStatus("ws_old", {
        active: [WORKSPACE] as never,
        archived: [ARCHIVED] as never,
      })
    ).toBe("archived");
    stubDaemon({ archivedIds: ["ws_1"] });
    renderWindow();
    expect(await screen.findByText("Project archived")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByTestId("files-explorer")).toBeNull());
  });

  it("Should re-root an open Files window and open the requested path (US-002.AC-6)", async () => {
    const calls = stubDaemon();
    const { container } = renderWindow();
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    act(() => requestFilesAppPlace("ws_1", { worktreeId: "wt-1", path: "README.md" }));
    await waitFor(() =>
      expect(
        calls.some(
          url =>
            url.pathname.endsWith("/files/entries") &&
            url.searchParams.get("worktree_id") === "wt-1"
        )
      ).toBe(true)
    );
    await waitFor(() =>
      expect(screen.getByTestId("file-viewer-header")).toHaveTextContent("README.md")
    );

    // A transcript path outside the root arrives as written, with no project path to persist.
    act(() =>
      requestFilesAppPlace(
        "ws_1",
        { worktreeId: "wt-1", path: null },
        outsideViewerTarget("/etc/hosts")
      )
    );
    expect(await screen.findByTestId("file-viewer-outside")).toHaveTextContent("/etc/hosts");
    expect(filesAppPlace("ws_1").path).toBeNull();

    // A terminal can reveal the project root without persisting a folder as an open file.
    const priorReads = calls.filter(url => url.pathname.endsWith("/files/content")).length;
    act(() =>
      requestFilesAppPlace("ws_1", { worktreeId: null, path: null }, directoryViewerTarget(""))
    );
    await waitFor(() => expect(screen.queryByTestId("file-viewer-outside")).toBeNull());
    expect(screen.queryByTestId("file-viewer-header")).toBeNull();
    expect(filesAppPlace("ws_1")).toEqual({ worktreeId: null, path: null });
    fireEvent.change(screen.getByTestId("files-filter"), { target: { value: "unrelated" } });
    fireEvent.click(screen.getByTestId("files-pane-search"));
    expect(screen.getByTestId("files-pane-search")).toHaveAttribute("aria-pressed", "true");
    // Collapse all acts on the tree, so it is not there while Search covers the tree.
    expect(screen.queryByTestId("files-collapse-all")).toBeNull();
    // An option is a toggle. The button that opens the glob fields says what it opened instead.
    const matchCase = screen.getByRole("button", { name: "Match case" });
    fireEvent.click(matchCase);
    expect(matchCase).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(matchCase);
    expect(matchCase).toHaveAttribute("aria-pressed", "false");
    const details = screen.getByRole("button", { name: "Include or exclude files" });
    expect(details).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(details);
    expect(details).toHaveAttribute("aria-expanded", "true");
    expect(details).not.toHaveAttribute("aria-pressed");
    fireEvent.click(details);
    act(() =>
      requestFilesAppPlace("ws_1", { worktreeId: null, path: null }, directoryViewerTarget(""))
    );
    expect(screen.getByTestId("files-pane-files")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("files-filter")).toHaveValue("");
    expect(calls.filter(url => url.pathname.endsWith("/files/content"))).toHaveLength(priorReads);
  });

  // US-001: a folder whose listing fails says so with Retry, instead of looking empty, and
  // asks again on Retry or on the next expansion (`retry: false` never would).
  it("Should show a failed folder with Retry and list it once the retry succeeds", async () => {
    let srcFails = true;
    const srcCalls: number[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        if (url.searchParams.get("path") === "src") {
          srcCalls.push(srcCalls.length);
          return srcFails
            ? Response.json({ code: "internal", error: "listing failed" }, { status: 500 })
            : Response.json({
                root,
                entries: [{ name: "main.go", path: "src/main.go", kind: "file", size: 1 }],
                truncated: false,
              });
        }
        return Response.json({
          root,
          entries: [{ name: "src", path: "src", kind: "directory" }],
          truncated: false,
        });
      })
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <div style={{ height: 500 }}>
            <FilesExplorer
              root={{ kind: "workspace", workspaceId: "ws_1" }}
              target={null}
              onOpenFile={() => {}}
            />
          </div>
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => expect(treeRow(container, "src/")).not.toBeNull());

    act(() => treeRow(container, "src/")!.click());
    expect(await screen.findByTestId("files-tree-folder-error")).toHaveTextContent(
      "src: Couldn't load this folder"
    );
    expect(srcCalls).toHaveLength(1);

    // Collapsing and re-expanding asks again.
    act(() => treeRow(container, "src/")!.click());
    act(() => treeRow(container, "src/")!.click());
    await waitFor(() => expect(srcCalls).toHaveLength(2));
    expect(await screen.findByTestId("files-tree-folder-error")).toBeInTheDocument();

    srcFails = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(treeRow(container, "src/main.go")).not.toBeNull());
    expect(screen.queryByTestId("files-tree-folder-error")).toBeNull();
    expect(srcCalls).toHaveLength(3);
  });

  // Perf audit P-5 and the status-snapshot contract. Invariant: Refresh refetches only the
  // folders on screen, each with `Cache-Control: no-cache`; a collapsed folder issues no request
  // (it is only marked stale), and a plain expansion never bypasses the snapshot.
  it("Should refresh only shown folders, fresh, and leave collapsed ones idle", async () => {
    const requests: { path: string; fresh: boolean }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
        const path = url.searchParams.get("path") ?? "";
        requests.push({ path, fresh: request.headers.get("cache-control") === "no-cache" });
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        const entries =
          path === ""
            ? [
                { name: "docs", path: "docs", kind: "directory" },
                { name: "src", path: "src", kind: "directory" },
              ]
            : [{ name: "a.txt", path: `${path}/a.txt`, kind: "file", size: 1 }];
        return Response.json({ root, entries, truncated: false });
      })
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <div style={{ height: 500 }}>
            <FilesExplorer
              root={{ kind: "workspace", workspaceId: "ws_1" }}
              target={null}
              onOpenFile={() => {}}
            />
          </div>
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => expect(treeRow(container, "src/")).not.toBeNull());

    // docs stays open; src is expanded, loaded, then collapsed.
    act(() => treeRow(container, "docs/")!.click());
    act(() => treeRow(container, "src/")!.click());
    await waitFor(() => expect(treeRow(container, "src/a.txt")).not.toBeNull());
    await waitFor(() => expect(treeRow(container, "docs/a.txt")).not.toBeNull());
    act(() => treeRow(container, "src/")!.click());
    expect(requests).toEqual([
      { path: "", fresh: false },
      { path: "docs", fresh: false },
      { path: "src", fresh: false },
    ]);

    requests.length = 0;
    fireEvent.click(screen.getByTestId("files-view-menu"));
    const refresh = await screen.findByTestId("files-refresh");
    // A folder is open, and Collapse all has its own button: the menu does not repeat it.
    expect(screen.queryByRole("menuitem", { name: "Collapse all" })).toBeNull();
    fireEvent.click(refresh);
    await waitFor(() => expect(requests).toHaveLength(2));
    expect(requests).toEqual(
      expect.arrayContaining([
        { path: "", fresh: true },
        { path: "docs", fresh: true },
      ])
    );

    // Re-expanding the collapsed folder reads it again (it was marked stale), from the snapshot.
    act(() => treeRow(container, "src/")!.click());
    await waitFor(() => expect(requests).toHaveLength(3));
    expect(requests[2]).toEqual({ path: "src", fresh: false });
  });

  // Greptile follow-up on revealKey. Invariant: choosing a folder in Go to file reveals it every
  // time, even when it is the same folder and the user collapsed it since.
  it("Should reveal the same Go to file folder again after the user collapsed it", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        if (url.pathname.endsWith("/files/find")) {
          return Response.json({
            root,
            query: url.searchParams.get("q"),
            results: [{ path: "web/src", kind: "directory", score: 10, match_ranges: [[4, 7]] }],
            indexed_files: 3,
            index_truncated: false,
          });
        }
        if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
        const path = url.searchParams.get("path") ?? "";
        const entries: Record<string, unknown[]> = {
          "": [{ name: "web", path: "web", kind: "directory" }],
          // A sibling file keeps `web/` its own row; a lone `src` would join it as `web / src`.
          web: [
            { name: "src", path: "web/src", kind: "directory" },
            { name: "package.json", path: "web/package.json", kind: "file", size: 1 },
          ],
          "web/src": [{ name: "main.tsx", path: "web/src/main.tsx", kind: "file", size: 1 }],
        };
        return Response.json({ root, entries: entries[path] ?? [], truncated: false });
      })
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <div style={{ height: 500 }}>
            <FilesExplorer
              root={{ kind: "workspace", workspaceId: "ws_1" }}
              target={null}
              onOpenFile={() => {}}
            />
          </div>
        </UIProvider>
      </QueryClientProvider>
    );
    const chooseFolder = async () => {
      fireEvent.click(screen.getByTestId("files-go-to-file"));
      fireEvent.change(await screen.findByTestId("go-to-file-input"), {
        target: { value: "src" },
      });
      const rows = await screen.findAllByTestId("go-to-file-row", {}, { timeout: 3000 });
      fireEvent.click(rows.find(row => row.dataset.path === "web/src")!);
      await waitFor(() => expect(screen.queryByTestId("go-to-file")).toBeNull());
    };
    await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());

    await chooseFolder();
    await waitFor(() => expect(treeRow(container, "web/src/main.tsx")).not.toBeNull());
    expect(treeRow(container, "web/")).toHaveAttribute("aria-expanded", "true");

    act(() => treeRow(container, "web/")!.click());
    await waitFor(() =>
      expect(treeRow(container, "web/")).toHaveAttribute("aria-expanded", "false")
    );

    await chooseFolder();
    await waitFor(() =>
      expect(treeRow(container, "web/")).toHaveAttribute("aria-expanded", "true")
    );
    await waitFor(() =>
      expect(treeRow(container, "web/src/")).toHaveAttribute("aria-selected", "true")
    );
    expect(treeRow(container, "web/src/main.tsx")).not.toBeNull();
  });

  it("Should reveal the same Go to file folder through a flattened lazy chain again", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        if (url.pathname.endsWith("/files/find")) {
          return Response.json({
            root,
            query: url.searchParams.get("q"),
            results: [{ path: "web/src", kind: "directory", score: 10, match_ranges: [[4, 7]] }],
            indexed_files: 3,
            index_truncated: false,
          });
        }
        if (!url.pathname.endsWith("/files/entries")) return new Response("{}", { status: 404 });
        const path = url.searchParams.get("path") ?? "";
        const entries: Record<string, unknown[]> = {
          "": [{ name: "web", path: "web", kind: "directory" }],
          web: [{ name: "src", path: "web/src", kind: "directory" }],
          "web/src": [{ name: "main.tsx", path: "web/src/main.tsx", kind: "file", size: 1 }],
        };
        return Response.json({ root, entries: entries[path] ?? [], truncated: false });
      })
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <div style={{ height: 500 }}>
            <FilesExplorer
              root={{ kind: "workspace", workspaceId: "ws_1" }}
              target={null}
              onOpenFile={() => {}}
            />
          </div>
        </UIProvider>
      </QueryClientProvider>
    );
    const chooseFolder = async () => {
      fireEvent.click(screen.getByTestId("files-go-to-file"));
      fireEvent.change(await screen.findByTestId("go-to-file-input"), {
        target: { value: "src" },
      });
      const rows = await screen.findAllByTestId("go-to-file-row", {}, { timeout: 3000 });
      fireEvent.click(rows.find(row => row.dataset.path === "web/src")!);
      await waitFor(() => expect(screen.queryByTestId("go-to-file")).toBeNull());
    };
    await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());

    await chooseFolder();
    await waitFor(() => expect(treeRow(container, "web/src/main.tsx")).not.toBeNull());
    expect(treeRow(container, "web/src/")).toHaveAttribute("aria-expanded", "true");
    expect(treeRow(container, "web/src/")).toHaveAttribute("aria-selected", "true");
    expect(treeRow(container, "web/")).toBeNull();

    act(() => treeRow(container, "web/src/")!.click());
    await waitFor(() =>
      expect(treeRow(container, "web/src/")).toHaveAttribute("aria-expanded", "false")
    );

    await waitFor(() => expect(treeRow(container, "web/src/main.tsx")).toBeNull());

    await chooseFolder();
    await waitFor(() =>
      expect(treeRow(container, "web/src/")).toHaveAttribute("aria-expanded", "true")
    );
    await waitFor(() =>
      expect(treeRow(container, "web/src/")).toHaveAttribute("aria-selected", "true")
    );
    expect(treeRow(container, "web/src/main.tsx")).not.toBeNull();
  });

  // Files app UX D4. Invariant: the tree comes back as it was left — its open folders and Show
  // ignored, for each root — and Collapse all forgets the open ones, listed or not.
  it("Should restore the expanded folders of a root and forget them on Collapse all", async () => {
    const listings = {
      "": [directory("web"), file("README.md")],
      web: [directory("web/src"), file("web/package.json")],
      "web/src": [file("web/src/main.tsx")],
    };
    stubListings(listings);
    const first = renderExplorer();
    await waitFor(() => expect(treeRow(first.container, "web/")).not.toBeNull());
    act(() => treeRow(first.container, "web/")!.click());
    await waitFor(() => expect(treeRow(first.container, "web/src/")).not.toBeNull());
    act(() => treeRow(first.container, "web/src/")!.click());
    await waitFor(() => expect(treeRow(first.container, "web/src/main.tsx")).not.toBeNull());
    first.unmount();

    const listed = stubListings(listings);
    const second = renderExplorer();
    await waitFor(() => expect(treeRow(second.container, "web/src/main.tsx")).not.toBeNull());
    expect([...listed].sort()).toEqual(["", "web", "web/src"]);

    fireEvent.click(screen.getByTestId("files-collapse-all"));
    await waitFor(() => expect(treeRow(second.container, "web/src/")).toBeNull());
    expect(screen.getByTestId("files-collapse-all")).toBeDisabled();
    second.unmount();

    const third = renderExplorer();
    await waitFor(() => expect(treeRow(third.container, "web/")).not.toBeNull());
    expect(treeRow(third.container, "web/")).toHaveAttribute("aria-expanded", "false");
  });

  // Invariant: the filter answers for the whole root, not only for the folders the tree listed,
  // and it never becomes the saved expansion.
  it("Should find a name in a folder that is not listed and keep the saved folders", async () => {
    stubListings({ "": [directory("web"), file("README.md")] }, [
      { path: "web/src/main.tsx", kind: "file" },
    ]);
    const { container } = renderExplorer();
    await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());
    fireEvent.change(screen.getByTestId("files-filter"), { target: { value: "main" } });
    expect(await screen.findByText("Searching other folders…")).toBeInTheDocument();
    await waitFor(() => expect(treeRow(container, "web/src/main.tsx")).not.toBeNull());
    expect(treeRow(container, "README.md")).toBeNull();
    fireEvent.change(screen.getByTestId("files-filter"), { target: { value: "" } });
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    expect(
      filesTreePrefsStore.getSnapshot().context.byRoot[filesTreeRootKey(CHECKOUT)]?.expanded
    ).toEqual([]);
  });

  // Invariant: a listing that leaves entries out does not prove that a folder is gone.
  it("Should keep an ignored folder open for later while Show ignored is off", async () => {
    filesTreePrefsStore.trigger.changed({
      key: filesTreeRootKey(CHECKOUT),
      patch: { expanded: ["cache/"], showIgnored: false },
    });
    stubListings({ "": [directory("web")], web: [file("web/main.tsx")] });
    const { container } = renderExplorer();
    await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());
    act(() => treeRow(container, "web/")!.click());
    await waitFor(() => expect(treeRow(container, "web/main.tsx")).not.toBeNull());
    expect(
      filesTreePrefsStore.getSnapshot().context.byRoot[filesTreeRootKey(CHECKOUT)]?.expanded
    ).toEqual(["cache/", "web/"]);
    // The hidden folder lists nothing here, and no note names it.
    expect(screen.queryByTestId("files-tree-notes")).toBeNull();
  });

  // Invariant: only a current listing proves that a folder is gone. An old one can lack a folder
  // that was created after it.
  it("Should keep a saved folder that an old listing lacks and drop it after a fresh one", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    onTestFinished(() => void vi.useRealTimers());
    const saved = () =>
      filesTreePrefsStore.getSnapshot().context.byRoot[filesTreeRootKey(CHECKOUT)]?.expanded;
    filesTreePrefsStore.trigger.changed({
      key: filesTreeRootKey(CHECKOUT),
      patch: { expanded: ["new/"] },
    });
    const listed = stubListings({
      "": [directory("docs"), directory("web")],
      docs: [file("docs/guide.md")],
      web: [file("web/main.tsx")],
    });
    const { client, container } = renderExplorer();
    await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());
    vi.setSystemTime(Date.now() + 60_000);
    act(() => treeRow(container, "web/")!.click());
    await waitFor(() => expect(treeRow(container, "web/main.tsx")).not.toBeNull());
    expect(saved()).toEqual(["new/", "web/"]);

    fireEvent.focus(window);
    await waitFor(() => expect(listed.filter(path => path === "")).toHaveLength(2));
    await waitFor(() => expect(client.isFetching()).toBe(0));
    act(() => treeRow(container, "docs/")!.click());
    await waitFor(() => expect(saved()).toEqual(["docs/", "web/"]));
  });

  // Invariant: Changed only shows each change and the way to it, and the "…" says that the tree
  // hides files.
  it("Should show only changed files and say that a view option hides the rest", async () => {
    stubListings({
      "": [
        directory("docs"),
        directory("web", { contains_changes: true }),
        file("go.mod", { git_status: "modified" }),
        file("README.md"),
      ],
    });
    const { container } = renderExplorer();
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    const menu = screen.getByRole("button", { name: "View options" });
    expect(menu).not.toHaveAttribute("aria-description");
    fireEvent.click(menu);
    fireEvent.click(await screen.findByRole("menuitemcheckbox", { name: "Show changed only" }));
    await waitFor(() => expect(treeRow(container, "README.md")).toBeNull());
    expect(treeRow(container, "docs/")).toBeNull();
    expect(treeRow(container, "go.mod")).not.toBeNull();
    expect(treeRow(container, "web/")).not.toBeNull();
    expect(menu).toHaveAttribute("aria-description", "File filters active");
  });

  // Invariant: the tree and its status follow the disk without a poll: coming back to the window
  // reads the folders on screen again, and a burst of focus events is one read.
  it("Should read the shown folders again when the browser window gets focus", async () => {
    const listed = stubListings({ "": [file("README.md")] });
    const { container } = renderExplorer();
    await waitFor(() => expect(treeRow(container, "README.md")).not.toBeNull());
    expect(listed).toEqual([""]);
    fireEvent.focus(window);
    fireEvent.focus(window);
    await waitFor(() => expect(listed).toEqual(["", ""]));
  });

  // Invariant: the refresh also reads the names that the filter found in folders not listed.
  it("Should ask for the filter's other folders again when the window gets focus", async () => {
    const matches: { path: string; kind: "file" }[] = [{ path: "web/main.tsx", kind: "file" }];
    stubListings({ "": [directory("web")] }, matches);
    const { container } = renderExplorer();
    await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());
    fireEvent.change(screen.getByTestId("files-filter"), { target: { value: "main" } });
    await waitFor(() => expect(treeRow(container, "web/main.tsx")).not.toBeNull());
    matches.push({ path: "web/main.css", kind: "file" });
    fireEvent.focus(window);
    await waitFor(() => expect(treeRow(container, "web/main.css")).not.toBeNull());
  });

  // Files app UX D4. Invariant: only a window on screen reads the disk again. The shell keeps the
  // others mounted: a hidden one requests nothing, and reads once each time it is shown again.
  describe("Automatic refresh in the shell", () => {
    const SESSIONS = [...sessionKeys.lists(), "test"];
    const session = (project: string, turn: string | null) => ({
      id: `s-${project}`,
      workspace_id: project,
      activity: turn ? { turn_id: turn } : undefined,
    });

    /** One Files window for each entry, `id: project`, all on one desktop. */
    async function openWindows(projects: Record<string, string>, hidden: string[] = []) {
      vi.useFakeTimers({ toFake: ["Date", "setTimeout", "clearTimeout"], shouldAdvanceTime: true });
      const listed: string[] = [];
      const daemon = { fails: false };
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL) => {
          const url = new URL(input instanceof Request ? input.url : String(input));
          const project = /workspaces\/([^/]+)\/files\/entries$/.exec(url.pathname)?.[1];
          if (!project) return new Response("{}", { status: 404 });
          listed.push(project);
          if (daemon.fails) {
            return Response.json({ code: "internal", error: "read failed" }, { status: 500 });
          }
          const root = { kind: "workspace", workspace_id: project, name: project };
          return Response.json({ root, entries: [file(`${project}.md`)], truncated: false });
        })
      );
      const ids = Object.keys(projects);
      const layout = (off: string[], focusedId: string | null = null) => ({
        activeDesktopId: "d1",
        focusedId,
        windows: Object.fromEntries(
          ids.map(id => [
            id,
            {
              desktopId: "d1",
              shown: !off.includes(id),
              route: { pathname: `/files/${projects[id]}`, search: {} },
            },
          ])
        ),
      });
      const projection = createAtom(layout(hidden));
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const turns = (turn: string | null) =>
        client.setQueryData(SESSIONS, {
          sessions: [...new Set(Object.values(projects))].map(project => session(project, turn)),
        });
      turns("t1");
      const { container } = render(
        <OsShellContext.Provider value={{ projection } as unknown as OsShellHandle}>
          <QueryClientProvider client={client}>
            <UIProvider>
              {ids.map(id => (
                <WindowScopeContext key={id} value={id}>
                  <div style={{ height: 500 }} data-testid={id}>
                    <FilesExplorer
                      root={{ kind: "workspace", workspaceId: projects[id]! }}
                      target={null}
                      onOpenFile={() => {}}
                    />
                  </div>
                </WindowScopeContext>
              ))}
            </UIProvider>
          </QueryClientProvider>
        </OsShellContext.Provider>
      );
      await waitFor(() => expect(listed).toHaveLength(new Set(Object.values(projects)).size));
      await waitFor(() => expect(client.isFetching()).toBe(0));
      listed.length = 0;
      /** Lets a debounced turn, the reads it starts and the focus interval pass. */
      const settle = async () => {
        await act(async () => {
          await vi.advanceTimersByTimeAsync(3_000);
        });
        await waitFor(() => expect(client.isFetching()).toBe(0));
      };
      return {
        container,
        daemon,
        listed,
        settle,
        endTurn: () => act(() => void turns(null)),
        show: (off: string[], focusedId?: string) =>
          act(() => projection.set(layout(off, focusedId))),
      };
    }
    afterEach(() => {
      vi.useRealTimers();
      vi.restoreAllMocks();
    });

    it("Should leave a hidden window idle and refresh it once when it is shown", async () => {
      const { endTurn, listed, settle, show } = await openWindows({ a: "ws_1", b: "ws_2" }, ["b"]);
      endTurn();
      await settle();
      fireEvent.focus(window);
      await settle();
      expect(listed).toEqual(["ws_1", "ws_1"]);

      listed.length = 0;
      show(["a"], "b");
      await settle();
      expect(listed).toEqual(["ws_2"]);
    });

    it("Should refresh a window once each time it comes back", async () => {
      const { listed, settle, show } = await openWindows({ a: "ws_1", b: "ws_2" }, ["b"]);
      show(["a"]);
      // The shell can report the focus after it shows the window.
      show(["a"], "b");
      await settle();
      expect(listed).toEqual(["ws_2"]);
      show(["b"], "a");
      await settle();
      expect(listed).toEqual(["ws_2", "ws_1"]);
    });

    it("Should read for the window on screen only when the page is shown again", async () => {
      const { listed, settle } = await openWindows({ a: "ws_1", b: "ws_2" }, ["b"]);
      let visibilityState: DocumentVisibilityState = "visible";
      vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visibilityState);
      const turnPage = (next: DocumentVisibilityState) => {
        visibilityState = next;
        fireEvent(document, new Event("visibilitychange", { bubbles: true }));
      };
      // Older than every stale time of the listings, so Query's own trigger would read them all.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(60_000);
      });
      turnPage("hidden");
      turnPage("visible");
      fireEvent.focus(window);
      await settle();
      expect(listed).toEqual(["ws_1"]);

      // The browser can also send the focus first.
      turnPage("hidden");
      fireEvent.focus(window);
      turnPage("visible");
      await settle();
      expect(listed).toEqual(["ws_1", "ws_1"]);

      // With the focus inside an HTML preview's frame, this page gets no focus event.
      turnPage("hidden");
      turnPage("visible");
      await settle();
      expect(listed).toEqual(["ws_1", "ws_1", "ws_1"]);
    });

    it("Should read on a quick return only when a turn ended meanwhile", async () => {
      const { endTurn, listed, show } = await openWindows({ a: "ws_1" });
      const pass = (ms: number) =>
        act(async () => {
          await vi.advanceTimersByTimeAsync(ms);
        });
      fireEvent.focus(window);
      show(["a"]);
      await pass(100);
      show([]);
      await pass(100);
      expect(listed).toEqual(["ws_1"]);

      show(["a"]);
      endTurn();
      // The end of a turn is reported after a short debounce.
      await pass(1_000);
      expect(listed).toEqual(["ws_1"]);
      show([]);
      await waitFor(() => expect(listed).toEqual(["ws_1", "ws_1"]));
    });

    it("Should refresh every window of a three-way split", async () => {
      const { endTurn, listed, settle } = await openWindows({ a: "ws_1", b: "ws_2", c: "ws_3" });
      endTurn();
      await settle();
      expect([...listed].sort()).toEqual(["ws_1", "ws_2", "ws_3"]);
    });

    it("Should read a root once for all its windows", async () => {
      const windows = { a: "ws_1", b: "ws_1", c: "ws_1" };
      const { endTurn, listed, settle, show } = await openWindows(windows, ["c"]);
      endTurn();
      await settle();
      fireEvent.focus(window);
      await settle();
      expect(listed).toEqual(["ws_1", "ws_1"]);
      show([], "c");
      await settle();
      expect(listed).toEqual(["ws_1", "ws_1", "ws_1"]);
    });

    // Invariant: a failed refresh never takes a loaded tree away; it says that the list is old.
    it("Should keep the tree when a refresh fails and clear the note after a good one", async () => {
      const { container, daemon, listed, settle } = await openWindows({ a: "ws_1" });
      await waitFor(() => expect(treeRow(container, "ws_1.md")).not.toBeNull());
      // The same element: a tree that mounts again starts from the top.
      const tree = container.querySelector("file-tree-container");
      daemon.fails = true;
      fireEvent.focus(window);
      expect(await screen.findByTestId("files-tree-stale")).toBeInTheDocument();
      expect(treeRow(container, "ws_1.md")).not.toBeNull();
      expect(container.querySelector("file-tree-container")).toBe(tree);

      await settle();
      daemon.fails = false;
      fireEvent.focus(window);
      await waitFor(() => expect(screen.queryByTestId("files-tree-stale")).toBeNull());
      expect(container.querySelector("file-tree-container")).toBe(tree);
      expect(listed).toHaveLength(2);
    });
  });

  describe("Open HTML page", () => {
    /** Serves `page.html` as `disk` describes it; `gate` holds the next reads of its text. */
    function stubPage() {
      const disk = { text: "r1", page: "p1", gate: Promise.resolve() };
      const requests = { text: 0, page: 0 };
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL) => {
          const url = new URL(input instanceof Request ? input.url : String(input));
          const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
          if (url.pathname.endsWith("/files/previews")) {
            requests.page += 1;
            return Response.json({
              preview: {
                url: "/api/file-previews/one/page.html",
                expires_at: new Date(Date.now() + 3_600_000).toISOString(),
                revision: disk.page,
              },
            });
          }
          if (url.pathname.endsWith("/files/content")) {
            requests.text += 1;
            await disk.gate;
            return Response.json({
              root,
              path: "page.html",
              kind: "text",
              size: 13,
              text: `<h1>${disk.text}</h1>`,
              revision: disk.text,
              truncated: false,
            });
          }
          if (url.pathname.endsWith("/files/entries")) {
            return Response.json({ root, entries: [file("page.html")], truncated: false });
          }
          return new Response("{}", { status: 404 });
        })
      );
      return { disk, requests };
    }

    async function openPage() {
      const { client } = renderExplorer(fileViewerTarget("page.html"));
      const live = await screen.findByTestId("file-html-live");
      const frames = () => [...live.querySelectorAll("iframe")];
      const [first] = frames();
      fireEvent.load(first!);
      const settled = () => waitFor(() => expect(client.isFetching()).toBe(0));
      return { frames, first, settled };
    }

    // Invariant: the same refresh asks about an open HTML page, which keeps its frame, and so its
    // scroll and state, while no file that it uses changed.
    it("Should keep the page when the window gets focus and nothing changed", async () => {
      const { requests } = stubPage();
      const { frames, first, settled } = await openPage();
      fireEvent.focus(window);
      await waitFor(() => expect(requests).toEqual({ text: 2, page: 2 }));
      await settled();
      expect(frames()).toEqual([first]);
    });

    it("Should load the page again when only another file it uses changed", async () => {
      const { disk } = stubPage();
      const { frames, first, settled } = await openPage();
      disk.page = "p2";
      fireEvent.focus(window);
      await waitFor(() => expect(frames()).toHaveLength(2));
      const [shown, next] = frames();
      expect(shown).toBe(first);
      fireEvent.load(next!);
      await settled();
      expect(frames()).toEqual([next]);
    });

    // The page's revision and the text's version report one edit of the file in two responses.
    it("Should load the page once for one change of the file itself", async () => {
      const { disk, requests } = stubPage();
      const { frames, settled } = await openPage();
      let release = () => {};
      disk.gate = new Promise<void>(resolve => {
        release = resolve;
      });
      disk.text = "r2";
      disk.page = "p2";
      fireEvent.focus(window);
      await waitFor(() => expect(frames()).toHaveLength(2));
      const next = frames()[1];
      fireEvent.load(next!);
      release();
      await waitFor(() => expect(requests.page).toBe(3));
      await settled();
      expect(frames()).toEqual([next]);
    });
  });

  // Invariant: the copy shortcuts name the row that has focus, else the open file.
  it("Should copy the focused row's path, else the open file's, from the keyboard", async () => {
    const clipboard = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    try {
      stubListings({ "": [directory("web"), file("README.md")] });
      const { container, client } = renderExplorer(fileViewerTarget("docs/guide.md"));
      client.setQueryData(workspaceDetailOptions("ws_1").queryKey, {
        workspace: { ...WORKSPACE, add_dirs: [], created_at: "", updated_at: "" },
      } as never);
      await waitFor(() => expect(treeRow(container, "web/")).not.toBeNull());
      const chord = { key: "ç", code: "KeyC", metaKey: true, altKey: true };
      fireEvent.keyDown(treeRow(container, "web/")!, {
        ...chord,
        shiftKey: true,
        composed: true,
      });
      expect(writeText).toHaveBeenLastCalledWith("web");
      fireEvent.keyDown(screen.getByTestId("files-filter"), chord);
      await waitFor(() => expect(writeText).toHaveBeenLastCalledWith("/r/docs/guide.md"));
      // AltGr arrives as Ctrl+Alt and types `ć`, so a text field keeps it.
      const altGrC = { key: "ć", code: "KeyC", ctrlKey: true, altKey: true };
      const platform = vi.spyOn(window.navigator, "platform", "get").mockReturnValue("Win32");
      expect(fireEvent.keyDown(screen.getByTestId("files-filter"), altGrC)).toBe(true);
      expect(fireEvent.keyDown(treeRow(container, "web/")!, { ...altGrC, composed: true })).toBe(
        false
      );
      platform.mockRestore();
    } finally {
      if (clipboard) Object.defineProperty(navigator, "clipboard", clipboard);
      else Reflect.deleteProperty(navigator, "clipboard");
    }
  });

  // US-012: remote FilesAppWindow routes workspace, worktree, and files reads through `/c/{id}`
  // and renders plain-English copy when `files:read` is denied.
  it("Should route remote Files reads through /c/{id} and render remote_scope_denied copy", async () => {
    const COMPUTER_ID = "cmp_7f3k2q9x";
    const remoteCalls: string[] = [];
    let denyFiles = false;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const request = input instanceof Request ? input : new Request(String(input));
        const url = new URL(request.url);
        remoteCalls.push(url.pathname);
        if (url.pathname === "/api/computers") {
          return Response.json({ computers: [], local: { run_agents: true } });
        }
        if (url.pathname === `/c/${COMPUTER_ID}/api/workspaces`) {
          const archived = url.searchParams.get("archived") === "true";
          return Response.json({
            workspaces: archived
              ? []
              : [
                  {
                    id: "ws_remote",
                    name: "remote-repo",
                    root_dir: "/srv/repo",
                    archived_at: null,
                  },
                ],
          });
        }
        if (url.pathname === `/c/${COMPUTER_ID}/api/workspaces/ws_remote/worktrees`) {
          return Response.json({ worktrees: [], discovered: [], repo: { git_backed: true } });
        }
        if (url.pathname === `/c/${COMPUTER_ID}/api/workspaces/ws_remote/files/entries`) {
          if (denyFiles) {
            return Response.json(
              {
                code: "remote_scope_denied",
                error: "scope files:read is required",
                details: { scope: "files:read" },
              },
              { status: 403 }
            );
          }
          return Response.json({
            root: { kind: "workspace", workspace_id: "ws_remote", name: "remote-repo" },
            entries: [
              { name: "remote-notes.txt", path: "remote-notes.txt", kind: "file", size: 12 },
            ],
            truncated: false,
          });
        }
        return new Response("not found", { status: 404 });
      })
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <ComputerScopeContext value={COMPUTER_ID}>
            <div style={{ height: 500 }}>
              <FilesAppWindow workspaceId="ws_remote" onSwitchProject={() => {}} />
            </div>
          </ComputerScopeContext>
        </UIProvider>
      </QueryClientProvider>
    );

    await waitFor(() => expect(treeRow(view.container, "remote-notes.txt")).not.toBeNull());
    expect(remoteCalls).toContain(`/c/${COMPUTER_ID}/api/workspaces/ws_remote/files/entries`);
    expect(remoteCalls).not.toContain("/api/workspaces/ws_remote/files/entries");

    denyFiles = true;
    view.unmount();
    const deniedClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={deniedClient}>
        <UIProvider>
          <ComputerScopeContext value={COMPUTER_ID}>
            <div style={{ height: 500 }}>
              <FilesAppWindow workspaceId="ws_remote" onSwitchProject={() => {}} />
            </div>
          </ComputerScopeContext>
        </UIProvider>
      </QueryClientProvider>
    );

    expect(await screen.findByTestId("files-tree-error")).toHaveTextContent(
      "Reading files isn't allowed from this device"
    );
  });
});

// Invariant: a click never piles up tabs, one viewer is mounted whatever the number of tabs, and
// a file comes back where the operator left it. The model itself is covered in files-place.test.ts.
describe("FilesAppWindow tabs and history", () => {
  const FILES: Record<string, { path: string; [field: string]: unknown }[]> = {
    "": [
      { name: "src", path: "src", kind: "directory", contains_changes: true },
      { name: "a.bin", path: "a.bin", kind: "file", size: 1 },
      { name: "b.bin", path: "b.bin", kind: "file", size: 1, git_status: "modified" },
      { name: "c.bin", path: "c.bin", kind: "file", size: 1 },
      { name: ".env", path: ".env", kind: "file", size: 1 },
    ],
    src: [{ name: "new.bin", path: "src/new.bin", kind: "file", size: 1, git_status: "untracked" }],
  };

  /**
   * Every file is binary, so a view is one plain scroller, and `.env` asks before it shows.
   * `gone` files are not on the disk.
   */
  function stubFiles(gone: ReadonlySet<string> = new Set()) {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(input instanceof Request ? input.url : String(input));
        const root = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };
        const path = url.searchParams.get("path") ?? "";
        if (url.pathname === "/api/workspaces") {
          const archived = url.searchParams.get("archived") === "true";
          return Response.json({ workspaces: archived ? [] : [WORKSPACE] });
        }
        if (url.pathname.endsWith("/worktrees")) {
          return Response.json({ worktrees: [], discovered: [], repo: { git_backed: true } });
        }
        if (url.pathname.endsWith("/files/content")) {
          return gone.has(path)
            ? Response.json({ code: "file_not_found", error: "file not found" }, { status: 404 })
            : Response.json({
                root,
                path,
                kind: path === ".env" && !url.searchParams.has("reveal") ? "sensitive" : "binary",
                size: 1,
                truncated: false,
              });
        }
        if (url.pathname.endsWith("/files/entries")) {
          const entries = (FILES[path] ?? []).filter(entry => !gone.has(entry.path));
          return Response.json({ root, entries, truncated: false });
        }
        return new Response("{}", { status: 404 });
      })
    );
  }

  beforeEach(() => {
    window.localStorage.clear();
    filesTreePrefsStore.trigger.changed({
      key: filesTreeRootKey(CHECKOUT),
      patch: { expanded: [], showIgnored: true },
    });
    filesAppPlaceStore.trigger.placed({
      workspaceId: "ws_1",
      place: { worktreeId: null, path: null },
    });
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  const treeRow = (path: string) =>
    document
      .querySelector("file-tree-container")
      ?.shadowRoot?.querySelector<HTMLElement>(`[data-type="item"][data-item-path="${path}"]`) ??
    null;
  const clickRow = async (path: string, clicks = 1) => {
    await waitFor(() => expect(treeRow(path)).not.toBeNull());
    for (let detail = 1; detail <= clicks; detail += 1) {
      fireEvent.click(treeRow(path)!, { detail });
    }
  };
  const tabs = () =>
    screen
      .queryAllByTestId("files-tab")
      .map(item => within(item).getByRole("tab").getAttribute("aria-label"));
  const tab = (name: string | RegExp) => screen.getByRole("tab", { name });
  const place = () => filesAppPlace("ws_1").path;

  it("Should reuse the preview tab, keep a double-clicked file, and show the strip from two files", async () => {
    stubFiles();
    renderWindow();
    await clickRow("a.bin");
    await clickRow("b.bin");
    expect(place()).toBe("b.bin");
    expect(screen.queryByTestId("files-tabs")).toBeNull();
    expect(screen.queryByRole("tabpanel")).toBeNull();

    await clickRow("b.bin", 2);
    await clickRow("c.bin");
    expect(tabs()).toEqual(["b.bin", "c.bin, preview"]);
    expect(tab("c.bin, preview")).toHaveAttribute("aria-selected", "true");
    expect(screen.getAllByTestId("file-viewer-header")).toHaveLength(1);

    // The strip's tabs and the one viewer are a tab list and its panel.
    const panel = () => screen.getByRole("tabpanel");
    expect(panel()).toHaveAccessibleName("c.bin, preview");
    expect(tab("c.bin, preview")).toHaveAttribute("aria-controls", panel().id);
    fireEvent.click(tab("b.bin"));
    expect(panel()).toHaveAccessibleName("b.bin");
    expect(tab("c.bin, preview")).not.toHaveAttribute("aria-controls");
    fireEvent.click(tab("c.bin, preview"));

    // Enter on the open file reaches the tree as a click with no count.
    fireEvent.click(treeRow("c.bin")!, { detail: 0 });
    expect(tabs()).toEqual(["b.bin", "c.bin"]);

    // Another surface opens in the preview tab too, and never replaces a kept one.
    act(() =>
      requestFilesAppPlace(
        "ws_1",
        { worktreeId: null, path: "a.bin" },
        fileViewerTarget("a.bin", 3)
      )
    );
    expect(tabs()).toEqual(["b.bin", "c.bin", "a.bin, preview"]);
    expect(
      JSON.parse(window.localStorage.getItem(filesAppPlaceStorageKey("ws_1")) ?? "{}")
    ).toMatchObject({
      worktreeId: null,
      path: "a.bin",
      roots: {
        "": {
          tabs: [
            { path: "b.bin", kept: true },
            { path: "c.bin", kept: true },
            { path: "a.bin", kept: false, line: 3 },
          ],
        },
      },
    });
  });

  it("Should keep a file that the tree's menu opens in a new tab, beside the preview tab", async () => {
    stubFiles();
    renderWindow();
    await clickRow("a.bin");
    fireEvent.contextMenu(treeRow("b.bin")!);
    fireEvent.click(await screen.findByRole("menuitem", { name: "Open in new tab" }));
    await waitFor(() => expect(tabs()).toEqual(["a.bin, preview", "b.bin"]));
    expect(place()).toBe("b.bin");
    // The next click still finds the preview tab.
    await clickRow("c.bin");
    expect(tabs()).toEqual(["c.bin, preview", "b.bin"]);
  });

  it("Should close from the menu, and for the shell only while the strip shows", async () => {
    stubFiles();
    renderWindow();
    for (const path of ["a.bin", "b.bin", "c.bin"]) await clickRow(path, 2);
    let closed = false;
    act(() => {
      closed = closeActiveFilesTab("ws_1");
    });
    expect(closed).toBe(true);
    expect(tabs()).toEqual(["a.bin", "b.bin"]);
    expect(place()).toBe("b.bin");

    fireEvent.contextMenu(tab("a.bin"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Close other tabs" }));
    expect(place()).toBe("a.bin");
    expect(screen.queryByTestId("files-tabs")).toBeNull();
    expect(closeActiveFilesTab("ws_1")).toBe(false);
  });

  it("Should step through the files with the header, the side buttons and the chord", async () => {
    vi.spyOn(window.navigator, "platform", "get").mockReturnValue("Linux x86_64");
    stubFiles();
    renderWindow();
    await clickRow("a.bin");
    await clickRow("b.bin");
    const back = () => screen.getByRole("button", { name: "Back" });
    const forward = () => screen.getByRole("button", { name: "Forward" });
    expect(forward()).toBeDisabled();
    fireEvent.click(back());
    expect(place()).toBe("a.bin");
    expect(back()).toBeDisabled();
    fireEvent.click(forward());
    expect(place()).toBe("b.bin");
    const app = screen.getByTestId("files-app");
    expect(fireEvent.mouseUp(app, { button: 3 })).toBe(false);
    expect(place()).toBe("a.bin");
    fireEvent.mouseUp(app, { button: 4 });
    expect(place()).toBe("b.bin");
    expect(fireEvent.keyDown(app, { key: "[", code: "BracketLeft", ctrlKey: true })).toBe(false);
    expect(place()).toBe("a.bin");
    // With no step left the chord goes on to the shell, but a side button never leaves the app.
    expect(fireEvent.keyDown(app, { key: "[", code: "BracketLeft", ctrlKey: true })).toBe(true);
    expect(fireEvent.mouseUp(app, { button: 3 })).toBe(false);
    expect(place()).toBe("a.bin");
  });

  it("Should bring a file back to its scroll position", async () => {
    vi.spyOn(Element.prototype, "scrollHeight", "get").mockReturnValue(2_000);
    vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(100);
    stubFiles();
    renderWindow();
    await clickRow("a.bin", 2);
    const scroller = () =>
      screen.getByTestId("file-viewer").querySelector<HTMLElement>(".overflow-auto")!;
    await screen.findByTestId("file-viewer-binary");
    scroller().scrollTop = 640;
    fireEvent.scroll(scroller());
    await clickRow("b.bin", 2);
    await waitFor(() => expect(tab("b.bin")).toHaveAttribute("aria-selected", "true"));
    expect(scroller().scrollTop).toBe(0);
    fireEvent.click(tab("a.bin"));
    await waitFor(() => expect(scroller().scrollTop).toBe(640));
  });

  // The explorer has one refresh, and coming back to the window is one of its triggers. It rereads
  // the open file and the folders on screen, and the marks of all the tabs follow those reads.
  it("Should keep the tabs of deleted files, struck through, after the explorer's refresh", async () => {
    const gone = new Set<string>();
    stubFiles(gone);
    renderWindow();
    for (const path of ["a.bin", "b.bin", "c.bin"]) await clickRow(path, 2);
    await screen.findByTestId("file-viewer-binary");
    expect(tabs()).toEqual(["a.bin", "b.bin", "c.bin"]);
    gone.add("a.bin").add("c.bin");
    fireEvent.focus(window);
    expect(await screen.findByTestId("file-viewer-not-found")).toBeInTheDocument();
    await waitFor(() =>
      expect(tabs()).toEqual(["a.bin, File not found", "b.bin", "c.bin, File not found"])
    );
  });

  it("Should mark a deleted sensitive file after a refresh of its shown contents", async () => {
    const gone = new Set<string>();
    stubFiles(gone);
    const saved = [".env", "a.bin"].map(path => ({ path, kept: true }));
    filesAppPlaceStore.trigger.placed({
      workspaceId: "ws_1",
      place: { worktreeId: null, path: ".env", roots: { "": { tabs: saved } } },
    });
    renderWindow();
    await waitFor(() => expect(treeRow("a.bin")).not.toBeNull());
    fireEvent.click(await screen.findByRole("button", { name: "Show contents" }));
    await screen.findByTestId("file-viewer-binary");
    expect(tabs()).toEqual([".env", "a.bin"]);
    gone.add(".env");
    // jsdom has no layout, so the splitter takes each real pointer press in this window as its own.
    fireEvent.click(screen.getByTestId("file-viewer-more"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Refresh" }));
    expect(await screen.findByTestId("file-viewer-not-found")).toBeInTheDocument();
    await waitFor(() => expect(tabs()).toEqual([".env, File not found", "a.bin"]));
    // The mark does not leave with the revealed view.
    fireEvent.click(tab("a.bin"));
    await screen.findByTestId("file-viewer-binary");
    expect(tabs()).toEqual([".env, File not found", "a.bin"]);
  });

  it("Should mark only the missing file when its name holds a line break", async () => {
    stubFiles();
    const saved = ["a.bin\nb.bin", "a.bin", "b.bin"].map(path => ({ path, kept: true }));
    filesAppPlaceStore.trigger.placed({
      workspaceId: "ws_1",
      place: { worktreeId: null, path: "a.bin", roots: { "": { tabs: saved } } },
    });
    renderWindow();
    await waitFor(() => expect(tabs()).toEqual(["a.bin\nb.bin, File not found", "a.bin", "b.bin"]));
  });

  it("Should start with the recent and the changed files, else with the short text", async () => {
    const gone = new Set<string>();
    stubFiles(gone);
    filesSearchPrefsStore.trigger.fileOpened({ key: "workspace:ws_1:", path: "docs/old.md" });
    const view = renderWindow();
    const changed = await screen.findByRole("region", { name: "Changed files" });
    await waitFor(() =>
      expect(within(changed).getByRole("button", { name: /new\.bin/ })).toHaveTextContent("U")
    );
    expect(within(changed).getByRole("img", { name: "Modified" })).toHaveTextContent("M");
    const recent = screen.getByRole("region", { name: "Recent files" });
    expect(within(recent).getAllByRole("button")[0]).toHaveAttribute("data-path", "docs/old.md");
    // The list rereads a folder that the tree keeps closed, with the explorer's own refresh.
    gone.add("src/new.bin");
    fireEvent.focus(window);
    await waitFor(() =>
      expect(within(changed).queryByRole("button", { name: /new\.bin/ })).toBeNull()
    );
    fireEvent.click(within(changed).getByRole("button", { name: /b\.bin/ }));
    expect(place()).toBe("b.bin");
    expect(screen.queryByTestId("files-start")).toBeNull();
    view.unmount();

    stubDaemon();
    filesAppPlaceStore.trigger.placed({
      workspaceId: "ws_1",
      place: { worktreeId: "wt-new", path: null },
    });
    renderWindow();
    expect(await screen.findByTestId("file-viewer-empty")).toHaveTextContent("Select a file");
  });
});
