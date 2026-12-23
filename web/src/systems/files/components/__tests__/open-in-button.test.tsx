import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { DropdownMenu, DropdownMenuContent, FileTree, UIProvider } from "@compozy/ui";

import type { CompozyShellBridge, OpenTarget } from "@/systems/os";
import { workspaceDetailOptions } from "@/systems/workspace";

import type { FileContentResponse, FilesRootRef } from "../../adapters/files-api";
import { FilesAddToChatContext } from "../../contexts/files-add-to-chat-context";
import { fileContentOptions } from "../../lib/query-options";
import { FilesTreeRowMenu } from "../files-tree-row-menu";
import { OpenInButton } from "../open-in-button";
import { FileMenuItems } from "../open-in-menu-items";

const navigate = vi.fn();
const notifyUser = vi.fn();
vi.mock("@/lib/user-feedback", () => ({ notifyUser: (...args: unknown[]) => notifyUser(...args) }));
vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => navigate,
}));

// Suite: the shared file menu (file-explorer US-006, `_uiux.md` S3/S5, `app-menus` File · Open in).
// Invariant: one tree in one order on every file surface — the verbs that stay here (Open, a
// folder's own), the ways out (the configured editor, else the first detected one, the other apps
// behind Open in, reveal, Download), chat, then the copy items; an item shows only where it works,
// so a sensitive file has no Download and no Copy contents; directories open without a line; a
// vanished editor is named and the list re-detected; the first detection shows a disabled loading
// row, never the Settings shortcut; a browser keeps everything but the desktop targets, and an HTML
// file opens there as a page. Boundary: the desktop bridge, the clipboard and `fetch` (stubbed).
const ROOT: FilesRootRef = { kind: "workspace", workspaceId: "ws_1" };
const COPY_ITEMS = ["Copy relative path", "Copy absolute path", "Copy name"];
const TEXT_FILE_ITEMS = ["Download", ...COPY_ITEMS, "Copy contents"];

function fileContent(path: string, body: Partial<FileContentResponse> = {}): FileContentResponse {
  return {
    root: { kind: "workspace", workspace_id: "ws_1", name: "Project" },
    path,
    kind: "text",
    size: 8,
    text: "content\n",
    truncated: false,
    ...body,
  };
}
const CURSOR: OpenTarget = { id: "cursor", label: "Cursor", kind: "editor", supportsLine: true };
const DEFAULT_APP: OpenTarget = {
  id: "default",
  label: "Default app",
  kind: "default",
  supportsLine: false,
};
const GHOSTTY: OpenTarget = {
  id: "ghostty",
  label: "Ghostty",
  kind: "terminal",
  supportsLine: false,
};
const FINDER: OpenTarget = { id: "reveal", label: "Finder", kind: "reveal", supportsLine: false };

function client() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  queryClient.setQueryData(workspaceDetailOptions("ws_1").queryKey, {
    workspace: {
      id: "ws_1",
      root_dir: "/repo",
      name: "Project",
      add_dirs: [],
      created_at: "2026-11-07T00:00:00Z",
      updated_at: "2026-11-07T00:00:00Z",
    },
  });
  const files = [
    fileContent("src/a.ts"),
    fileContent("README.md"),
    fileContent("docs/page.html"),
    fileContent("big.log", { truncated: true }),
    fileContent(".env", { kind: "sensitive", sensitive: true, text: undefined }),
    fileContent("report.pdf", { kind: "binary", text: undefined }),
    fileContent(".env.pdf", { kind: "sensitive", sensitive: true, text: undefined }),
  ];
  for (const file of files) {
    queryClient.setQueryData(fileContentOptions(ROOT, file.path, false).queryKey, file);
  }
  return queryClient;
}

function renderWith(ui: ReactNode) {
  return render(
    <QueryClientProvider client={client()}>
      <UIProvider>{ui}</UIProvider>
    </QueryClientProvider>
  );
}

function bridge(targets: () => OpenTarget[], openWith = vi.fn(async () => ({ status: "opened" }))) {
  const listOpenTargets = vi.fn(async () => targets());
  window.compozyShell = {
    platform: "darwin",
    files: { openInEditor: vi.fn(), openWith, listOpenTargets },
  } as unknown as CompozyShellBridge;
  return { listOpenTargets, openWith };
}

/** The item's label without its shortcut and decorative icons such as a logo's SVG title. */
function visibleLabel(item: HTMLElement): string {
  const copy = item.cloneNode(true) as HTMLElement;
  const extras = '[aria-hidden="true"], [data-slot="dropdown-menu-shortcut"]';
  for (const extra of copy.querySelectorAll(extras)) extra.remove();
  return copy.textContent ?? "";
}

async function openMenu() {
  fireEvent.click(await screen.findByRole("button", { name: "Choose application" }));
  return await screen.findByRole("menu");
}

/** Opens `Open in ▸` and returns its submenu. */
async function openSubmenu(menu: HTMLElement) {
  await userEvent.click(within(menu).getByRole("menuitem", { name: "Open in" }));
  const refresh = await screen.findByRole("menuitem", { name: "Refresh list" });
  return refresh.closest<HTMLElement>('[role="menu"]')!;
}

function labels(menu: HTMLElement): string[] {
  return within(menu)
    .getAllByRole("menuitem")
    .map(item => visibleLabel(item));
}

describe("OpenInButton", () => {
  beforeEach(() => localStorage.removeItem("compozy.open-target"));
  afterEach(() => {
    delete window.compozyShell;
    navigate.mockReset();
    localStorage.removeItem("compozy.open-target");
  });

  it("Should lead with the configured editor and Finder, the rest behind Open in (US-006.AC-2)", async () => {
    const configured: OpenTarget = { ...CURSOR, id: "configured", label: "Configured editor" };
    const { openWith } = bridge(() => [configured, CURSOR, FINDER]);
    renderWith(<OpenInButton root={ROOT} path="src/a.ts" line={4} />);
    const menu = await openMenu();
    expect(labels(menu)).toEqual([
      "Open in Configured editor",
      "Open in",
      "Reveal in Finder",
      ...TEXT_FILE_ITEMS,
    ]);
    const submenu = await openSubmenu(menu);
    expect(labels(submenu)).toEqual(["Cursor", "Refresh list", "Editor settings…"]);
    await userEvent.click(within(submenu).getByRole("menuitem", { name: "Cursor" }));
    await waitFor(() =>
      expect(openWith).toHaveBeenCalledWith({
        target: "cursor",
        path: "/repo/src/a.ts",
        line: 4,
        column: 1,
        roots: ["/repo", "/repo"],
      })
    );
  });

  it("Should list the default app and terminals behind Open in and remember only an editor", async () => {
    const { openWith } = bridge(() => [CURSOR, DEFAULT_APP, GHOSTTY, FINDER]);
    renderWith(<OpenInButton root={ROOT} path="src/a.ts" />);
    const submenu = await openSubmenu(await openMenu());
    expect(labels(submenu)).toEqual(["Default app", "Ghostty", "Refresh list", "Editor settings…"]);
    await userEvent.click(within(submenu).getByRole("menuitem", { name: "Ghostty" }));
    await waitFor(() =>
      expect(openWith).toHaveBeenCalledWith(expect.objectContaining({ target: "ghostty" }))
    );
    expect(await screen.findByRole("button", { name: "Open in Cursor" })).toBeInTheDocument();
    expect(localStorage.getItem("compozy.open-target")).toBeNull();
  });

  it("Should open Editor settings from Open in", async () => {
    bridge(() => [CURSOR, FINDER]);
    renderWith(<OpenInButton root={ROOT} path="src/a.ts" />);
    const submenu = await openSubmenu(await openMenu());
    expect(labels(submenu)).toEqual(["Refresh list", "Editor settings…"]);
    await userEvent.click(within(submenu).getByRole("menuitem", { name: "Editor settings…" }));
    expect(navigate).toHaveBeenCalledWith({ to: "/settings/general" });
  });

  it("Should lead with the first detected editor while no editor command is set (US-006.AC-1)", async () => {
    bridge(() => [CURSOR, FINDER]);
    renderWith(<OpenInButton root={ROOT} path="src/a.ts" />);
    expect(await screen.findByRole("button", { name: "Open in Cursor" })).toBeInTheDocument();
  });

  it("Should offer Set an editor in Settings with no editor and reveal from the primary (US-006.AC-5)", async () => {
    const { openWith } = bridge(() => [FINDER]);
    renderWith(<OpenInButton root={ROOT} path="src/a.ts" line={9} />);
    const menu = await openMenu();
    expect(within(menu).getByRole("menuitem", { name: "Set an editor in Settings" })).toBeVisible();
    expect(within(menu).queryByText("Configured editor")).toBeNull();
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Set an editor in Settings" }));
    expect(navigate).toHaveBeenCalledWith({ to: "/settings/general" });

    fireEvent.click(await screen.findByRole("button", { name: "Reveal in Finder" }));
    await waitFor(() =>
      expect(openWith).toHaveBeenCalledWith({
        target: "reveal",
        path: "/repo/src/a.ts",
        roots: ["/repo", "/repo"],
      })
    );
  });

  // A root can hold a folder named `~`; a link that leaves the root keeps its home path.
  it.each([
    [false, "/repo/~/note.txt", COPY_ITEMS],
    [true, "~/note.txt", ["Copy absolute path", "Copy name"]],
  ])(
    "Should tell a ~ folder of the root from a home path (external: %s)",
    async (external, path, copies) => {
      const { openWith } = bridge(() => [CURSOR, FINDER]);
      renderWith(<OpenInButton root={ROOT} path="~/note.txt" external={external} />);
      const menu = await openMenu();
      await within(menu).findByRole("menuitem", { name: "Open in Cursor" });
      expect(labels(menu).filter(label => COPY_ITEMS.includes(label))).toEqual(copies);
      fireEvent.click(within(menu).getByRole("menuitem", { name: "Open in Cursor" }));
      await waitFor(() => expect(openWith).toHaveBeenCalledWith(expect.objectContaining({ path })));
    }
  );

  it("Should re-detect the list on Refresh list and after an editor vanished (US-006.EC-1)", async () => {
    let targets = [CURSOR, FINDER];
    const openWith = vi.fn(async () => ({
      status: "error",
      code: "target_unavailable",
      message: "Cursor is no longer available.",
    }));
    const { listOpenTargets } = bridge(() => targets, openWith);
    renderWith(<OpenInButton root={ROOT} path="src/a.ts" />);
    const submenu = await openSubmenu(await openMenu());
    await userEvent.click(within(submenu).getByRole("menuitem", { name: "Refresh list" }));
    await waitFor(() => expect(listOpenTargets).toHaveBeenCalledTimes(2));

    targets = [FINDER];
    fireEvent.click(await screen.findByRole("button", { name: "Open in Cursor" }));
    await waitFor(() =>
      expect(notifyUser).toHaveBeenCalledWith({
        tone: "error",
        message: "Cursor is no longer available.",
      })
    );
    expect(await screen.findByRole("button", { name: "Reveal in Finder" })).toBeInTheDocument();
    expect(listOpenTargets).toHaveBeenCalledTimes(3);
  });
});

describe("FilesTreeRowMenu", () => {
  afterEach(() => {
    delete window.compozyShell;
  });

  function treeRow(container: HTMLElement, path: string): HTMLElement {
    const element = container
      .querySelector("file-tree-container")
      ?.shadowRoot?.querySelector<HTMLElement>(`[data-type="item"][data-item-path="${path}"]`);
    if (!element) throw new Error(`row ${path} is not rendered`);
    return element;
  }

  function renderTree() {
    return renderWith(
      <div style={{ height: 300 }}>
        <FileTree
          aria-label="Project files"
          paths={["web/", ".env", ".env.pdf", "README.md", "big.log", "report.pdf"]}
          rowMenu={item => (
            <FilesTreeRowMenu
              root={ROOT}
              item={item}
              onOpenFile={vi.fn()}
              onCollapseFolder={vi.fn()}
              onSearchInFolder={vi.fn()}
            />
          )}
        />
      </div>
    );
  }

  it("Should open a directory without a line from its row menu (US-006.AC-4)", async () => {
    const { openWith } = bridge(() => [CURSOR, DEFAULT_APP, FINDER]);
    const { container } = renderTree();
    await waitFor(() => treeRow(container, "web/"));
    fireEvent.contextMenu(treeRow(container, "web/"));
    const menu = await screen.findByRole("menu", { name: "Actions for web" });
    expect(await within(menu).findByRole("menuitem", { name: "Reveal in Finder" })).toBeVisible();
    expect(labels(menu)).toEqual([
      "Collapse folder",
      "Search in folder",
      "Open in Cursor",
      "Open in",
      "Reveal in Finder",
      ...COPY_ITEMS,
    ]);
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Open in Cursor" }));
    await waitFor(() =>
      expect(openWith).toHaveBeenCalledWith({
        target: "cursor",
        path: "/repo/web",
        roots: ["/repo", "/repo"],
      })
    );
  });

  it("Should leave the default app out of a folder's Open in", async () => {
    bridge(() => [CURSOR, DEFAULT_APP, GHOSTTY, FINDER]);
    const { container } = renderTree();
    await waitFor(() => treeRow(container, "web/"));
    fireEvent.contextMenu(treeRow(container, "web/"));
    const menu = await screen.findByRole("menu", { name: "Actions for web" });
    await within(menu).findByRole("menuitem", { name: "Open in Cursor" });
    expect(labels(await openSubmenu(menu))).toEqual([
      "Ghostty",
      "Refresh list",
      "Editor settings…",
    ]);
  });

  async function openRowMenu(container: HTMLElement, path: string) {
    await waitFor(() => treeRow(container, path));
    fireEvent.contextMenu(treeRow(container, path));
    return await screen.findByRole("menu", { name: `Actions for ${path.replace(/\/$/, "")}` });
  }

  it("Should keep every verb but the desktop targets in the browser (US-006.AC-6)", async () => {
    const { container } = renderTree();
    expect(labels(await openRowMenu(container, "README.md"))).toEqual(["Open", ...TEXT_FILE_ITEMS]);
  });

  it("Should add a file or a folder to a chat where the window can (Files app UX D6)", async () => {
    const addToChat = vi.fn();
    const { container } = renderWith(
      <FilesAddToChatContext value={addToChat}>
        <div style={{ height: 300 }}>
          <FileTree
            aria-label="Project files"
            paths={["web/", "README.md"]}
            rowMenu={item => (
              <FilesTreeRowMenu
                root={ROOT}
                item={item}
                onOpenFile={vi.fn()}
                onCollapseFolder={vi.fn()}
                onSearchInFolder={vi.fn()}
              />
            )}
          />
        </div>
      </FilesAddToChatContext>
    );
    const file = await openRowMenu(container, "README.md");
    fireEvent.click(within(file).getByRole("menuitem", { name: "Add to chat" }));
    expect(addToChat).toHaveBeenLastCalledWith({ root: ROOT, path: "README.md", directory: false });

    // The browser ends the click, with its focus change, before the next right-click. Two events in
    // one task would let the first menu's late close request close the second menu.
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    const folder = await openRowMenu(container, "web/");
    fireEvent.click(within(folder).getByRole("menuitem", { name: "Add to chat" }));
    expect(addToChat).toHaveBeenLastCalledWith({ root: ROOT, path: "web", directory: true });
  });

  it("Should offer Copy contents only for a whole text and no Download for a sensitive file", async () => {
    const first = renderTree();
    expect(labels(await openRowMenu(first.container, "big.log"))).toEqual([
      "Open",
      "Download",
      ...COPY_ITEMS,
    ]);
    first.unmount();
    const second = renderTree();
    expect(labels(await openRowMenu(second.container, ".env"))).toEqual(["Open", ...COPY_ITEMS]);
  });

  it.each([
    ["report.pdf", ["Open", "Download", ...COPY_ITEMS]],
    [".env.pdf", ["Open", ...COPY_ITEMS]],
  ])("Should offer Download for media only when the daemon serves %s", async (path, items) => {
    const { container } = renderTree();
    expect(labels(await openRowMenu(container, path))).toEqual(items);
  });
});

describe("FileMenuItems", () => {
  const clipboard = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  afterEach(() => {
    if (clipboard) Object.defineProperty(navigator, "clipboard", clipboard);
    else Reflect.deleteProperty(navigator, "clipboard");
    delete window.compozyShell;
  });

  function renderMenu(onOpenInFiles: () => void, selectedLine?: number) {
    renderWith(
      <DropdownMenu open>
        <DropdownMenuContent aria-label="File">
          <FileMenuItems
            host="dropdown"
            root={ROOT}
            request={{ path: "src/a.ts", line: 3 }}
            selectedLine={selectedLine}
            leading={[
              { kind: "item", id: "files", label: "Open in Files", onSelect: onOpenInFiles },
            ]}
          />
        </DropdownMenuContent>
      </DropdownMenu>
    );
    return screen.findByRole("menu", { name: "File" });
  }

  it("Should keep a surface's own verb ahead of the shared tree (Changes: Open in Files)", async () => {
    bridge(() => [CURSOR, FINDER]);
    const onOpenInFiles = vi.fn();
    const menu = await renderMenu(onOpenInFiles);
    await within(menu).findByRole("menuitem", { name: "Open in Cursor" });
    expect(labels(menu)).toEqual([
      "Open in Files",
      "Open in Cursor",
      "Open in",
      "Reveal in Finder",
      ...TEXT_FILE_ITEMS,
    ]);
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Open in Files" }));
    expect(onOpenInFiles).toHaveBeenCalledOnce();
  });

  it("Should show a disabled loading row, not the Settings shortcut, until editors are detected", async () => {
    window.compozyShell = {
      platform: "darwin",
      files: {
        openInEditor: vi.fn(),
        openWith: vi.fn(),
        listOpenTargets: vi.fn(() => new Promise<OpenTarget[]>(() => {})),
      },
    } as unknown as CompozyShellBridge;
    const menu = await renderMenu(vi.fn());
    expect(labels(menu)).toEqual(["Open in Files", "Finding editors…", ...TEXT_FILE_ITEMS]);
    expect(within(menu).getByRole("menuitem", { name: "Finding editors…" })).toHaveAttribute(
      "aria-disabled",
      "true"
    );
  });

  it.each([
    ["Copy relative path", "src/a.ts"],
    ["Copy absolute path", "/repo/src/a.ts"],
    ["Copy name", "a.ts"],
    ["Copy path with line", "src/a.ts:3"],
    ["Copy contents", "content\n"],
  ])("Should write the right text for %s", async (label, text) => {
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    const menu = await renderMenu(vi.fn(), 3);
    const item = within(menu)
      .getAllByRole("menuitem")
      .find(candidate => visibleLabel(candidate) === label);
    fireEvent.click(item!);
    expect(writeText).toHaveBeenCalledWith(text);
  });

  // Invariant: a browser opens a tab only during a click, and the page's URL comes after a request.
  // The click reserves the tab; the page gets no opener and no referrer; a failure gives the tab back.
  describe("Open preview in browser", () => {
    const PAGE_URL = `${window.location.origin}/api/file-previews/one/page.html`;

    function reservedTab() {
      const sent: { href: string; rel: string }[] = [];
      const tabDocument = document.implementation.createHTMLDocument();
      tabDocument.addEventListener("click", event => {
        event.preventDefault();
        const { href, rel } = event.target as HTMLAnchorElement;
        sent.push({ href, rel });
      });
      const tab = { document: tabDocument, opener: window, closed: false, close: vi.fn() };
      return { tab, sent };
    }

    /** Chooses the item; the daemon answers only after `grant` or `refuse`. */
    async function choosePreview(tab: Window | null) {
      let answer: (response: Response) => void = () => {};
      const answered = new Promise<Response>(resolve => {
        answer = resolve;
      });
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL) => {
          const url = new URL(input instanceof Request ? input.url : String(input));
          if (url.pathname === "/api/workspaces/ws_1/files/previews") return answered;
          return Response.json({ error: "not found" }, { status: 404 });
        })
      );
      const openWindow = vi.spyOn(window, "open").mockReturnValue(tab);
      renderWith(
        <DropdownMenu open>
          <DropdownMenuContent aria-label="File">
            <FileMenuItems host="dropdown" root={ROOT} request={{ path: "docs/page.html" }} />
          </DropdownMenuContent>
        </DropdownMenu>
      );
      const menu = await screen.findByRole("menu", { name: "File" });
      expect(labels(menu)).toEqual(["Open preview in browser", ...TEXT_FILE_ITEMS]);
      fireEvent.click(within(menu).getByRole("menuitem", { name: "Open preview in browser" }));
      expect(openWindow.mock.calls).toEqual([["", "_blank"]]);
      return {
        openWindow,
        grant: () =>
          answer(
            Response.json({
              preview: {
                url: "/api/file-previews/one/page.html",
                expires_at: "2099-01-01T00:00:00Z",
                revision: "r1",
              },
            })
          ),
        refuse: () => answer(Response.json({ error: "gone", code: "not_found" }, { status: 404 })),
      };
    }

    afterEach(() => {
      vi.restoreAllMocks();
      vi.unstubAllGlobals();
    });

    it("Should send the tab that the click reserved to the page", async () => {
      const { tab, sent } = reservedTab();
      const { grant, openWindow } = await choosePreview(tab as unknown as Window);
      expect(tab.opener).toBeNull();
      grant();
      await waitFor(() => expect(sent).toEqual([{ href: PAGE_URL, rel: "noreferrer" }]));
      expect(openWindow).toHaveBeenCalledOnce();
    });

    it("Should give the reserved tab back when the daemon refuses the page", async () => {
      const { tab, sent } = reservedTab();
      const { refuse } = await choosePreview(tab as unknown as Window);
      refuse();
      await waitFor(() => expect(tab.close).toHaveBeenCalledOnce());
      expect(sent).toEqual([]);
    });

    it("Should open the URL directly where no tab can be reserved, as in the desktop app", async () => {
      const { grant, openWindow } = await choosePreview(null);
      grant();
      await waitFor(() =>
        expect(openWindow).toHaveBeenLastCalledWith(PAGE_URL, "_blank", "noopener,noreferrer")
      );
    });
  });
});
