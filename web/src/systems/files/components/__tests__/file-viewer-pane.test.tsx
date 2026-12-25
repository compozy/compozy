import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { toast, Toaster, UIProvider } from "@compozy/ui";

import { workspaceDetailOptions } from "@/systems/workspace";
import type { CompozyShellBridge } from "@/systems/os";

import type { FileSearchFile, FilesRootRef } from "../../adapters/files-api";
import {
  fileViewerTarget,
  outsideViewerTarget,
  type FileViewerTarget,
} from "../../lib/file-viewer-target";
import { FilesAddToChatContext } from "../../contexts/files-add-to-chat-context";
import { fileViewerModeStore } from "../../hooks/use-file-viewer-mode";
import { viewerWrapStore } from "../../hooks/use-viewer-wrap";
import type { FilePdfView } from "../file-pdf-view";
import { FileViewerPane } from "../file-viewer-pane";
import { FilesSearchResults } from "../files-search-results";
import { OpenInButton } from "../open-in-button";

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => vi.fn(),
}));

// pdf.js needs a worker and a canvas. Its own suite owns the drawing; here only the source counts.
vi.mock("../file-pdf-view", () => ({
  FilePdfView: ({ url, documentKey }: Parameters<typeof FilePdfView>[0]) => (
    <div data-testid="file-viewer-pdf" data-src={url} data-document-key={documentKey} />
  ),
}));

// Suite: file viewer states (file-explorer US-003, US-004; UT-055).
// Invariant: every file kind the daemon reports renders an explicit state — never garbage or a
// silent blank — and sensitive content is requested with `reveal=true` only after Show contents.
// Owning layer: FileViewerPane over the files adapter. Boundary: `fetch` (stubbed).
const ROOT: FilesRootRef = { kind: "session", workspaceId: "ws_1", sessionId: "sess-1" };
const ROOT_PAYLOAD = { kind: "workspace", workspace_id: "ws_1", name: "compozy" };

function frame(client: QueryClient, ui: ReactNode) {
  return (
    <QueryClientProvider client={client}>
      <UIProvider>
        <div style={{ height: 400 }}>{ui}</div>
      </UIProvider>
    </QueryClientProvider>
  );
}

function renderPane(ui: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(frame(client, ui));
  return { ...view, client, rerenderPane: (next: ReactNode) => view.rerender(frame(client, next)) };
}

/** The project reads that the file menu makes for a path on disk. */
function projectRead(pathname: string): Response | null {
  if (pathname === "/api/workspaces/ws_1") {
    return Response.json({
      workspace: { id: "ws_1", root_dir: "/repo", name: "Project", add_dirs: [] },
    });
  }
  return pathname === "/api/workspaces/ws_1/worktrees" ? Response.json({ worktrees: [] }) : null;
}

/** Answers the project reads, and gives every other request to `handler`. */
function stubContent(handler: (url: URL) => Response) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const request = input instanceof Request ? input : new Request(String(input));
    const url = new URL(request.url);
    return projectRead(url.pathname) ?? handler(url);
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

function content(body: Record<string, unknown>) {
  return Response.json({ root: ROOT_PAYLOAD, truncated: false, ...body });
}

async function refreshFile() {
  await userEvent.click(screen.getByRole("button", { name: "More actions" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Refresh" }));
}

describe("FileViewerPane", () => {
  afterEach(() => {
    delete window.compozyShell;
    vi.unstubAllGlobals();
  });

  it("Should ask for a file when nothing is selected and keep an outside path as written", () => {
    const view = renderPane(<FileViewerPane root={ROOT} target={null} />);
    expect(screen.getByText("Select a file")).toBeInTheDocument();
    view.unmount();
    renderPane(<FileViewerPane root={ROOT} target={outsideViewerTarget("/tmp/report.md")} />);
    expect(screen.getByText("Outside this project")).toBeInTheDocument();
    expect(screen.getByText("/tmp/report.md")).toBeInTheDocument();
  });

  it("Should gate a sensitive file until Show contents and reveal only on request", async () => {
    const fetchMock = stubContent(url =>
      url.searchParams.get("reveal") === "true"
        ? content({ path: ".env", kind: "text", size: 12, text: "TOKEN=secret\n", sensitive: true })
        : content({ path: ".env", kind: "sensitive", size: 12, sensitive: true })
    );
    const view = renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget(".env")} />);
    expect(await screen.findByText("Sensitive file")).toBeInTheDocument();
    const urls = () => fetchMock.mock.calls.map(([input]) => String((input as Request).url));
    expect(urls().some(url => url.includes("reveal"))).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Show contents" }));
    await waitFor(() => expect(screen.queryByText("Sensitive file")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("file-viewer-text")).toBeInTheDocument());
    expect(urls().filter(url => url.includes("reveal=true"))).toHaveLength(1);
    // Reopening the file brings the gate back (US-004.AC-4).
    view.rerenderPane(<FileViewerPane root={ROOT} target={fileViewerTarget(".env")} />);
    expect(await screen.findByText("Sensitive file")).toBeInTheDocument();
  });

  it("Should name a non-text file explicitly", async () => {
    stubContent(() => content({ path: "a.bin", kind: "binary", size: 2_400_000 }));
    renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("a.bin")} />);
    const state = (await screen.findByText("Binary file")).closest("[data-slot='empty']");
    expect(state).toHaveTextContent("a.bin");
    expect(state).toHaveTextContent("2.3 MB · No preview");
  });

  it("Should show the truncation banner for text over the read cap", async () => {
    stubContent(() =>
      content({
        path: "big.log",
        kind: "text",
        size: 14.2 * 1024 * 1024,
        text: "x\n",
        truncated: true,
      })
    );
    renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("big.log")} />);
    expect(await screen.findByTestId("file-viewer-truncated")).toHaveTextContent(
      "Showing the first 1 MB of 14.2 MB"
    );
  });

  it("Should report a missing file with its path, a tree refresh and its folder", async () => {
    stubContent(() =>
      Response.json({ error: "file not found", code: "file_not_found" }, { status: 404 })
    );
    const onRefreshTree = vi.fn();
    const onRevealFolder = vi.fn();
    renderPane(
      <FileViewerPane
        root={ROOT}
        target={fileViewerTarget("internal/api/gone.go")}
        onRefreshTree={onRefreshTree}
        onRevealFolder={onRevealFolder}
      />
    );
    expect(await screen.findByText("File not found")).toBeInTheDocument();
    expect(screen.getByText("internal/api/gone.go")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show its folder" }));
    expect(onRevealFolder).toHaveBeenCalledWith("internal/api");
    fireEvent.click(screen.getByRole("button", { name: "Refresh tree" }));
    expect(onRefreshTree).toHaveBeenCalledTimes(1);
  });

  // US-003.EC-2/EC-3: a refresh never leaves old text on screen as if it were current.
  it("Should replace the text with File not found when a refresh finds the file deleted", async () => {
    let deleted = false;
    stubContent(() =>
      deleted
        ? Response.json({ error: "file not found", code: "file_not_found" }, { status: 404 })
        : content({ path: "a.ts", kind: "text", size: 14, text: "const old = 1;" })
    );
    renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("a.ts")} />);
    expect(await screen.findByTestId("file-viewer-focus")).toBeInTheDocument();
    deleted = true;
    await refreshFile();
    expect(await screen.findByText("File not found")).toBeInTheDocument();
    expect(screen.queryByTestId("file-viewer-focus")).toBeNull();
  });

  it("Should keep the text under a stale notice when a refresh fails transiently", async () => {
    let failing = false;
    stubContent(() =>
      failing
        ? Response.json({ error: "busy", code: "internal" }, { status: 500 })
        : content({ path: "a.ts", kind: "text", size: 14, text: "const old = 1;" })
    );
    renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("a.ts")} />);
    expect(await screen.findByTestId("file-viewer-focus")).toBeInTheDocument();
    failing = true;
    await refreshFile();
    expect(await screen.findByTestId("file-viewer-stale")).toHaveTextContent(
      "Couldn't refresh this file. Showing the last loaded version."
    );
    expect(screen.getByTestId("file-viewer-focus")).toBeInTheDocument();
  });

  // UT-055. Invariant: Open in exists only with the desktop target bridge (US-006.AC-6).
  it("Should render no Open in control without the desktop target bridge (UT-055)", () => {
    const control = <OpenInButton>Open in</OpenInButton>;
    const browser = renderPane(control);
    expect(browser.container).not.toHaveTextContent("Open in");
    browser.unmount();

    window.compozyShell = {
      platform: "darwin",
      files: { openInEditor: vi.fn() },
    } as unknown as CompozyShellBridge;
    const legacyDesktop = renderPane(control);
    expect(legacyDesktop.container).not.toHaveTextContent("Open in");
    legacyDesktop.unmount();

    window.compozyShell = {
      platform: "darwin",
      files: { openInEditor: vi.fn(), listOpenTargets: vi.fn() },
    } as unknown as CompozyShellBridge;
    renderPane(control);
    expect(screen.getByText("Open in")).toBeInTheDocument();
  });
  it("Should select an application and remember it on the primary Open in button", async () => {
    localStorage.removeItem("compozy.open-target");
    const openWith = vi.fn(async () => ({ status: "opened" as const }));
    window.compozyShell = {
      platform: "darwin",
      files: {
        openInEditor: vi.fn(),
        openWith,
        listOpenTargets: async () => [
          { id: "configured", label: "Configured editor", kind: "editor", supportsLine: true },
          { id: "cursor", label: "Cursor", kind: "editor", supportsLine: true },
        ],
      },
    } as unknown as CompozyShellBridge;
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(workspaceDetailOptions("ws_1").queryKey, {
      workspace: {
        id: "ws_1",
        root_dir: "/repo",
        name: "Project",
        add_dirs: [],
        created_at: "2026-11-07T00:00:00Z",
        updated_at: "2026-11-07T00:00:00Z",
      },
    });
    render(
      frame(
        client,
        <OpenInButton root={{ kind: "workspace", workspaceId: "ws_1" }} path="a.ts" line={12} />
      )
    );
    await screen.findByRole("button", { name: "Choose application" });
    fireEvent.click(screen.getByRole("button", { name: "Choose application" }));
    // The configured editor leads the menu; the other detected editors sit behind Open in.
    await userEvent.click(await screen.findByRole("menuitem", { name: "Open in" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Cursor" }));
    await waitFor(() =>
      expect(openWith).toHaveBeenCalledWith({
        target: "cursor",
        path: "/repo/a.ts",
        line: 12,
        column: 1,
        roots: ["/repo", "/repo"],
      })
    );
    expect(await screen.findByRole("button", { name: "Open in Cursor" })).toBeInTheDocument();
    expect(localStorage.getItem("compozy.open-target")).toBe("cursor");
    localStorage.removeItem("compozy.open-target");
  });

  // Suite: rendered previews (#1605). Invariant: a file with a rendered form opens in its
  // remembered mode (Preview by default), Source/Preview/Split stay one click or Cmd+Shift+V
  // apart, relative references stay inside the same root, and media stream from the raw route.
  describe("Preview", () => {
    const MARKDOWN = [
      "---",
      "title: Guide",
      "---",
      "# Overview",
      "",
      "| Key | Value |",
      "| --- | ----- |",
      "| a   | 1     |",
      "",
      "```mermaid",
      "graph TD; A-->B",
      "```",
      "",
      "See [the setup](./setup.md#install) and ![diagram](../assets/flow.png).",
    ].join("\n");
    const RAW_PREFIX = "/api/workspaces/ws_1/sessions/sess-1/files/raw/";

    function stubFile(path: string, body: Record<string, unknown>) {
      stubContent(() => content({ path, size: 512, revision: "r1", ...body }));
    }

    afterEach(() => {
      for (const kind of ["html", "markdown", "svg", "table"] as const) {
        fileViewerModeStore.trigger.modeChosen({ kind, mode: "preview" });
      }
    });

    it("Should open Markdown rendered and keep relative links and images in the root", async () => {
      stubFile("docs/guide.md", { kind: "text", text: MARKDOWN });
      const onOpenFile = vi.fn();
      renderPane(
        <FileViewerPane
          root={ROOT}
          target={fileViewerTarget("docs/guide.md")}
          onOpenFile={onOpenFile}
        />
      );
      const preview = await screen.findByTestId("file-viewer-markdown-preview");
      expect(screen.getByTestId("file-viewer-focus")).toHaveAttribute("data-mode", "preview");
      expect(await screen.findByRole("heading", { name: "Overview" })).toBeInTheDocument();
      expect(preview.querySelector("table")).not.toBeNull();
      expect(preview.textContent).toContain("title: Guide");
      const image = screen.getByRole("img", { name: "diagram" });
      expect(new URL(image.getAttribute("src") ?? "").pathname).toBe(
        `${RAW_PREFIX}assets/flow.png`
      );
      fireEvent.click(screen.getByText("the setup"));
      expect(onOpenFile).toHaveBeenCalledWith("docs/setup.md");
    });

    it("Should switch Source, Preview and Split, remembering the choice for the kind", async () => {
      stubFile("README.md", { kind: "text", text: "# Readme\n" });
      const view = renderPane(
        <FileViewerPane root={ROOT} target={fileViewerTarget("README.md")} />
      );
      await screen.findByTestId("file-viewer-markdown-preview");
      fireEvent.click(screen.getByTestId("file-viewer-mode-split"));
      expect(screen.getByTestId("file-viewer-split")).toBeInTheDocument();
      expect(screen.getByTestId("file-viewer-text")).toBeInTheDocument();
      expect(screen.getByTestId("file-viewer-markdown-preview")).toBeInTheDocument();

      fireEvent.click(screen.getByTestId("file-viewer-mode-source"));
      expect(screen.getByTestId("file-viewer-focus")).toHaveAttribute("data-mode", "source");
      expect(screen.queryByTestId("file-viewer-markdown-preview")).toBeNull();

      view.rerenderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("README.md")} />);
      expect(await screen.findByTestId("file-viewer-focus")).toHaveAttribute("data-mode", "source");
    });

    it("Should flip Source and Preview with Cmd+Shift+V and show Find over the source", async () => {
      stubFile("notes.md", { kind: "text", text: "# Notes\nfoo\n" });
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("notes.md")} />);
      const viewer = await screen.findByTestId("file-viewer-focus");
      viewer.focus();
      fireEvent.keyDown(viewer, { key: "v", code: "KeyV", metaKey: true, shiftKey: true });
      expect(viewer).toHaveAttribute("data-mode", "source");
      fireEvent.keyDown(viewer, { key: "v", code: "KeyV", metaKey: true, shiftKey: true });
      expect(viewer).toHaveAttribute("data-mode", "preview");
      fireEvent.keyDown(viewer, { key: "f", code: "KeyF", metaKey: true });
      expect(viewer).toHaveAttribute("data-mode", "source");
      expect(await screen.findByTestId("viewer-find-input")).toBeInTheDocument();
    });

    it("Should mark a diagnostic column in Source until Find takes over", async () => {
      stubFile("main.ts", { kind: "text", text: "first\nsecond\n" });
      renderPane(
        <FileViewerPane root={ROOT} target={fileViewerTarget("main.ts", 2, undefined, 3)} />
      );
      const viewer = await screen.findByTestId("file-viewer-text");
      expect(viewer).toHaveAttribute("data-find-active-line", "2");
      expect(viewer).toHaveAttribute("data-find-matches", "1");
      fireEvent.keyDown(screen.getByTestId("file-viewer-focus"), {
        key: "f",
        code: "KeyF",
        metaKey: true,
      });
      await screen.findByTestId("viewer-find-input");
      expect(viewer).not.toHaveAttribute("data-find-active-line");
    });

    it("Should open at a line in Source, and offer no preview for truncated text", async () => {
      stubFile("guide.md", { kind: "text", text: "# A\n\nb\n" });
      const view = renderPane(
        <FileViewerPane root={ROOT} target={fileViewerTarget("guide.md", 3)} />
      );
      expect(await screen.findByTestId("file-viewer-focus")).toHaveAttribute("data-mode", "source");
      expect(screen.getByTestId("file-viewer-mode")).toBeInTheDocument();
      view.unmount();

      stubFile("huge.md", { kind: "text", text: "# A\n", truncated: true, size: 3 * 1024 * 1024 });
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("huge.md")} />);
      expect(await screen.findByTestId("file-viewer-truncated")).toBeInTheDocument();
      expect(screen.queryByTestId("file-viewer-mode")).toBeNull();
      expect(screen.getByTestId("file-viewer-focus")).toHaveAttribute("data-mode", "source");
    });

    it("Should show an SVG as an image and its markup in Source", async () => {
      const svg = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="4" height="4"/></svg>';
      stubFile("logo.svg", { kind: "image", image_mime: "image/svg+xml", image_base64: btoa(svg) });
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("logo.svg")} />);
      expect(await screen.findByRole("img", { name: "logo.svg" })).toBeInTheDocument();
      fireEvent.click(screen.getByTestId("file-viewer-mode-source"));
      expect(screen.getByTestId("file-viewer-text")).toBeInTheDocument();
    });

    it("Should render CSV as a table", async () => {
      stubFile("data/people.csv", { kind: "text", text: "id,name\n1,ada\n" });
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("data/people.csv")} />);
      const table = await screen.findByTestId("file-viewer-table-preview");
      expect(table).toHaveAttribute("data-row-count", "1");
    });

    describe("HTML", () => {
      const PAGE = "<h1>Report</h1><script>document.title = 'ran'</script>";
      const PROJECT: FilesRootRef = { kind: "workspace", workspaceId: "ws_1" };

      /** Serves the file and answers each preview request with `grant`; returns their paths. */
      function stubPage(grant: () => Response) {
        const requested: string[] = [];
        stubContent(url => {
          if (url.pathname.endsWith("/files/previews")) {
            requested.push(url.pathname);
            return grant();
          }
          if (url.pathname.endsWith("/sessions/sess-1")) {
            return Response.json({
              session: { id: "sess-1", workspace_id: "ws_1", worktree_id: "wt_1" },
            });
          }
          return content({
            path: "docs/page.html",
            size: PAGE.length,
            revision: "r1",
            kind: "text",
            text: PAGE,
          });
        });
        return requested;
      }

      const granted = (url: string, revision = "p1") =>
        Response.json({
          preview: {
            url,
            expires_at: new Date(Date.now() + 3_600_000).toISOString(),
            revision,
          },
        });

      const page = () => screen.getByTestId("file-html-live").querySelectorAll("iframe");

      it("Should run the page in its own origin, from the worktree the session works in", async () => {
        const requested = stubPage(() => granted("/api/file-previews/one/page.html"));
        renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("docs/page.html")} />);
        const live = await screen.findByTestId("file-html-live");
        expect(requested).toEqual(["/api/workspaces/ws_1/worktrees/wt_1/files/previews"]);
        const frame = live.querySelector("iframe");
        expect(frame).toHaveAttribute("src", "/api/file-previews/one/page.html");
        expect(frame?.getAttribute("sandbox")).toContain("allow-scripts");
        expect(frame?.getAttribute("sandbox")).not.toContain("allow-same-origin");
        expect(screen.queryByTestId("file-html-static-note")).toBeNull();
      });

      it("Should load the page again on Refresh, behind the one on screen", async () => {
        const requested = stubPage(() => granted("/api/file-previews/one/page.html"));
        renderPane(<FileViewerPane root={PROJECT} target={fileViewerTarget("docs/page.html")} />);
        await screen.findByTestId("file-html-live");
        const [first] = page();
        fireEvent.load(first!);
        // The page navigated itself: its URL is checked, and an unchanged one keeps the frame.
        fireEvent.load(first!);
        await waitFor(() => expect(requested).toHaveLength(2));
        expect([...page()]).toEqual([first]);

        await refreshFile();
        await waitFor(() => expect(page()).toHaveLength(2));
        expect(page()[0]).toBe(first);
        const next = page()[1]!;
        fireEvent.load(next);
        expect([...page()]).toEqual([next]);
      });

      it("Should replace a page whose URL is lost with one load of the new one", async () => {
        let grant = () => granted("/api/file-previews/one/page.html");
        stubPage(() => grant());
        renderPane(<FileViewerPane root={PROJECT} target={fileViewerTarget("docs/page.html")} />);
        await screen.findByTestId("file-html-live");
        const [first] = page();
        fireEvent.load(first!);
        // The daemon restarted: the next check answers with another URL and another revision.
        grant = () => granted("/api/file-previews/two/page.html", "p2");
        fireEvent.load(first!);
        await waitFor(() => expect(page()).toHaveLength(2));
        const next = page()[1]!;
        expect(next).toHaveAttribute("src", "/api/file-previews/two/page.html");
        fireEvent.load(next);
        expect([...page()]).toEqual([next]);
      });

      // Invariant: the page is not trusted. It opens nothing without a click, and nothing by itself
      // after a click in the app. After a click in the page it opens one URL in a browser, and at
      // most one each second where the app denies the tab.
      describe("Links that leave the page", () => {
        const LINK = "https://example.com/docs";

        // The guards count time across tests, so each test starts after the last one's activation.
        let clock = Date.now();
        beforeEach(() => {
          clock += 60_000;
          vi.useFakeTimers({ toFake: ["Date"], now: clock });
        });
        afterEach(() => {
          toast.dismiss();
          vi.useRealTimers();
          vi.restoreAllMocks();
          Reflect.deleteProperty(navigator, "userActivation");
        });

        /** Shows a loaded page. `activation` stands for the browser's state of the last click. */
        async function showPage(activation?: { isActive: boolean }) {
          Object.defineProperty(navigator, "userActivation", {
            configurable: true,
            value: activation,
          });
          const open = vi.spyOn(window, "open").mockReturnValue(null);
          const requested = stubPage(() => granted("/api/file-previews/one/page.html"));
          renderPane(
            <>
              <FileViewerPane root={PROJECT} target={fileViewerTarget("docs/page.html")} />
              <Toaster />
            </>
          );
          await screen.findByTestId("file-html-live");
          const frame = page()[0]!;
          fireEvent.load(frame);
          const ask = (data: unknown, source: Window | null = frame.contentWindow) =>
            act(() => {
              window.dispatchEvent(new MessageEvent("message", { data, source }));
            });
          return { open, ask, frame, requested };
        }
        const openLink = (href: string) => ({ type: "compozy:preview-open-link", href });

        it("Should open a clicked link in the browser", async () => {
          const activation = { isActive: true };
          const { open, ask } = await showPage(activation);
          // A browser consumes the activation when it opens the tab.
          open.mockImplementation(() => {
            activation.isActive = false;
            return null;
          });
          ask(openLink(LINK));
          ask(openLink(LINK));
          expect(open.mock.calls).toEqual([[LINK, "_blank", "noopener,noreferrer"]]);
          activation.isActive = true;
          ask(openLink("mailto:a@example.com"));
          expect(open).toHaveBeenCalledTimes(2);
        });

        it("Should open links clicked one second apart where the app denies the tab", async () => {
          const { open, ask } = await showPage({ isActive: true });
          const second = "https://example.com/pricing";
          ask(openLink(LINK));
          vi.setSystemTime(Date.now() + 999);
          ask(openLink(second));
          expect(open.mock.calls.map(([url]) => url)).toEqual([LINK]);
          vi.setSystemTime(Date.now() + 1);
          ask(openLink(second));
          expect(open.mock.calls.map(([url]) => url)).toEqual([LINK, second]);
        });

        it("Should ask first when the click can be one in the app", async () => {
          const { open, ask } = await showPage({ isActive: true });
          // The click that opens the file also activates the app.
          fireEvent.pointerDown(document.body);
          for (let index = 1; index <= 20; index += 1) {
            ask(openLink(`https://site-${index}.example.com/docs`));
          }
          const question = await screen.findByText("This page wants to open site-20.example.com");
          const toasts = document.querySelectorAll<HTMLElement>("[data-sonner-toast]");
          expect(toasts).toHaveLength(1);
          expect(toasts[0]).toContainElement(question);
          expect(open).not.toHaveBeenCalled();
          fireEvent.click(within(toasts[0]!).getByRole("button", { name: "Open" }));
          expect(open.mock.calls.map(([url]) => url)).toEqual(["https://site-20.example.com/docs"]);

          vi.setSystemTime(Date.now() + 5_001);
          ask(openLink(LINK));
          expect(open).toHaveBeenLastCalledWith(LINK, "_blank", "noopener,noreferrer");
          expect(open).toHaveBeenCalledTimes(2);
        });

        it.each([
          ["no click", { isActive: false }],
          ["a browser that does not report clicks", undefined],
        ])("Should open nothing with %s", async (_name, activation) => {
          const { open, ask } = await showPage(activation);
          ask(openLink(LINK));
          expect(open).not.toHaveBeenCalled();
        });

        it("Should refuse other senders, shapes, schemes and the app itself", async () => {
          const { open, ask } = await showPage({ isActive: true });
          ask(openLink(LINK), window);
          ask(openLink(LINK), null);
          ask({ ...openLink(LINK), extra: true });
          ask({ type: "compozy:preview-open-link", href: 1 });
          ask(LINK);
          const app = `${window.location.origin}/about.html`;
          for (const href of ["javascript:alert(1)", "file:///etc/passwd", "/relative", "", app]) {
            ask(openLink(href));
          }
          expect(open).not.toHaveBeenCalled();
          ask(openLink(LINK));
          expect(open).toHaveBeenCalledTimes(1);
        });

        it("Should bring the page back once when a click leads it to a blocked URL", async () => {
          const { open, ask, frame, requested } = await showPage({ isActive: true });
          const leave = (from: HTMLIFrameElement) => {
            const violation = new Event("securitypolicyviolation");
            fireEvent(document, Object.assign(violation, { effectiveDirective: "frame-src" }));
            fireEvent.load(from);
          };
          // Links and the recovery do not hold each other back.
          ask(openLink(LINK));
          leave(frame);
          await waitFor(() => expect(page()[0]).not.toBe(frame));
          const [next] = page();
          expect(page()).toHaveLength(1);
          fireEvent.load(next!);
          // The page leaves again on its own: its URL is checked, and the frame stays.
          leave(next!);
          await waitFor(() => expect(requested).toHaveLength(3));
          expect([...page()]).toEqual([next]);
          vi.setSystemTime(Date.now() + 1_000);
          ask(openLink(LINK), next!.contentWindow);
          expect(open).toHaveBeenCalledTimes(2);
        });
      });

      it("Should show the file without scripts, and say so, where no page is served", async () => {
        const requested = stubPage(() =>
          Response.json({ error: "not HTML", code: "not_html" }, { status: 422 })
        );
        const view = renderPane(
          <FileViewerPane root={PROJECT} target={fileViewerTarget("docs/page.html")} />
        );
        expect(await screen.findByTestId("file-html-static-note")).toHaveTextContent(
          "Scripts are off here."
        );
        expect(screen.getByTestId("file-viewer-html-preview")).toHaveAttribute(
          "sandbox",
          "allow-same-origin"
        );
        expect(requested).toHaveLength(1);
        view.unmount();

        // A remote computer serves no page to this browser, so nothing is asked of it.
        renderPane(
          <FileViewerPane
            root={{ ...PROJECT, computerId: "cmp_7f3k2q9x" }}
            target={fileViewerTarget("docs/page.html")}
          />
        );
        expect(await screen.findByTestId("file-html-static-note")).toBeInTheDocument();
        expect(requested).toHaveLength(1);
      });

      it("Should offer Try again when the page URL request fails", async () => {
        let up = false;
        stubPage(() =>
          up
            ? granted("/api/file-previews/two/page.html")
            : Response.json({ error: "internal error", code: "internal_error" }, { status: 500 })
        );
        renderPane(<FileViewerPane root={PROJECT} target={fileViewerTarget("docs/page.html")} />);
        expect(await screen.findByText("Couldn't load the preview")).toBeInTheDocument();
        up = true;
        fireEvent.click(screen.getByRole("button", { name: "Try again" }));
        expect(await screen.findByTestId("file-html-live")).toBeInTheDocument();
      });

      it("Should lay the page out at the chosen width and remember it", async () => {
        stubPage(() => granted("/api/file-previews/one/page.html"));
        const view = renderPane(
          <FileViewerPane root={PROJECT} target={fileViewerTarget("docs/page.html")} />
        );
        await screen.findByTestId("file-html-live");
        fireEvent.click(screen.getByRole("button", { name: "390 px wide" }));
        expect(screen.getByTestId("file-html-live")).toHaveAttribute("data-page-width", "390");
        view.rerenderPane(
          <FileViewerPane root={PROJECT} target={fileViewerTarget("docs/page.html")} />
        );
        expect(await screen.findByTestId("file-html-live")).toHaveAttribute(
          "data-page-width",
          "390"
        );
        fireEvent.click(screen.getByRole("button", { name: "Fit" }));
        expect(screen.getByTestId("file-html-live")).toHaveAttribute("data-page-width", "fit");
      });
    });

    it("Should stream video and oversized images from the raw-bytes route", async () => {
      stubFile("media/demo.mp4", { kind: "binary", size: 80 * 1024 * 1024 });
      const view = renderPane(
        <FileViewerPane root={ROOT} target={fileViewerTarget("media/demo.mp4")} />
      );
      const video = (await screen.findByTestId("file-viewer-video")).querySelector("video");
      expect(new URL(video?.getAttribute("src") ?? "").pathname).toBe(
        `${RAW_PREFIX}media/demo.mp4`
      );
      view.unmount();

      const workspaceRoot: FilesRootRef = {
        kind: "workspace",
        workspaceId: "ws_1",
        worktreeId: "wt 1",
      };
      stubFile("shots/big.png", { kind: "image", image_mime: "image/png", truncated: true });
      renderPane(
        <FileViewerPane root={workspaceRoot} target={fileViewerTarget("shots/big.png")} />
      );
      const image = await screen.findByRole("img", { name: "big.png" });
      const first = new URL(image.getAttribute("src") ?? "");
      expect(first.pathname).toBe("/api/workspaces/ws_1/worktrees/wt%201/files/raw/shots/big.png");
      // An image the browser cannot load names the state; Refresh asks for the bytes again.
      fireEvent.error(image);
      expect(await screen.findByText("Image too large to preview")).toBeInTheDocument();
      await refreshFile();
      const retried = await screen.findByRole("img", { name: "big.png" });
      expect(retried.getAttribute("src")).not.toBe(first.href);
    });
  });

  // Suite: raw-byte views across refreshes. Invariant: only a changed file or the reader's own
  // Refresh asks for the bytes again, so a turn never moves a PDF's page or restarts a player.
  describe("Refresh of raw-byte views", () => {
    const VIEWS = [
      { path: "docs/report.pdf", kind: "binary" },
      // An all-ASCII PDF reads as text and still draws from its bytes.
      { path: "docs/ascii.pdf", kind: "text", text: "%PDF-1.4" },
      { path: "media/demo.mp4", kind: "binary" },
      { path: "media/voice.mp3", kind: "binary" },
      { path: "shots/big.png", kind: "image", image_mime: "image/png", truncated: true },
    ];

    it.each(VIEWS)("Should load $path again only for a change or Refresh", async file => {
      let disk = { revision: "stat:1", size: 900 };
      const fetchMock = stubContent(() => content({ ...file, ...disk }));
      const view = renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget(file.path)} />);
      const shown = () =>
        view.container
          .querySelector("[data-src], video, audio, img")
          ?.getAttribute(file.path.endsWith(".pdf") ? "data-src" : "src");
      await waitFor(() => expect(shown()).toContain(`/files/raw/${file.path}?`));
      const first = shown();
      const element = view.container.querySelector("[data-src], video, audio, img");
      // What the end of a turn does to the open file.
      const settleTurn = () =>
        act(async () => {
          await view.client.invalidateQueries();
          // The query tells its views about the answer in a later task.
          await new Promise(resolve => setTimeout(resolve, 0));
        });
      const reads = () =>
        fetchMock.mock.calls.filter(([input]) =>
          new URL((input as Request).url).pathname.endsWith("/files/content")
        );

      await settleTurn();
      expect(reads()).toHaveLength(2);
      expect(shown()).toBe(first);

      disk = { revision: "stat:2", size: 900 };
      await settleTurn();
      await waitFor(() => expect(shown()).not.toBe(first));
      const changed = shown();
      // The view stays mounted, so it keeps its page, zoom and scroll.
      expect(view.container.querySelector("[data-src], video, audio, img")).toBe(element);

      // An older daemon sends one revision for every binary file; the size still tells.
      disk = { revision: "stat:2", size: 901 };
      await settleTurn();
      await waitFor(() => expect(shown()).not.toBe(changed));
      const grown = shown();

      await refreshFile();
      await waitFor(() => expect(shown()).not.toBe(grown));
    });
  });

  // Suite: viewer controls (Files UX D5). Invariant: every open file offers its path, its view
  // options and a way out, and each control changes only what it names.
  describe("Viewer controls", () => {
    const source = ["first", "second line", "third"].join("\n");
    const stubText = () =>
      stubContent(url =>
        content({ path: url.searchParams.get("path"), kind: "text", size: 24, text: source })
      );

    const clipboard = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    afterEach(() => {
      if (clipboard) Object.defineProperty(navigator, "clipboard", clipboard);
      else Reflect.deleteProperty(navigator, "clipboard");
      viewerWrapStore.trigger.wrapChanged({ wrap: false });
      fileViewerModeStore.trigger.modeChosen({ kind: "markdown", mode: "preview" });
    });

    it("Should wrap lines with Alt+Z, keep it for the next file, and leave Preview alone", async () => {
      stubText();
      const view = renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("a.ts")} />);
      expect(await screen.findByTestId("file-viewer-text")).not.toHaveAttribute("data-wrap");
      // macOS reports the composed character, so the chord reads the physical key.
      const altZ = { key: "Ω", code: "KeyZ", altKey: true };
      fireEvent.keyDown(screen.getByTestId("file-viewer-focus"), altZ);
      expect(screen.getByTestId("file-viewer-text")).toHaveAttribute("data-wrap", "true");
      await userEvent.click(screen.getByRole("button", { name: "More actions" }));
      const wrapItem = await screen.findByRole("menuitemcheckbox", { name: /Word wrap/ });
      expect(wrapItem).toHaveAttribute("aria-checked", "true");
      await userEvent.keyboard("{Escape}");
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());

      view.rerenderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("b.ts")} />);
      expect(await screen.findByTestId("file-viewer-text")).toHaveAttribute("data-wrap", "true");

      view.rerenderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("notes.md")} />);
      await screen.findByTestId("file-viewer-markdown-preview");
      await userEvent.click(screen.getByRole("button", { name: "More actions" }));
      expect(await screen.findByRole("menuitem", { name: "Refresh" })).toBeInTheDocument();
      expect(screen.queryByRole("menuitemcheckbox", { name: /Word wrap/ })).toBeNull();
      await userEvent.keyboard("{Escape}");
      fireEvent.keyDown(screen.getByTestId("file-viewer-focus"), altZ);
      expect(viewerWrapStore.getSnapshot().context.wrap).toBe(true);
    });

    it("Should leave Alt+Z to the text field that has the focus", async () => {
      stubText();
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("a.ts")} />);
      const viewer = await screen.findByTestId("file-viewer-focus");
      fireEvent.keyDown(viewer, { key: "f", code: "KeyF", metaKey: true });
      const input = await screen.findByTestId("viewer-find-input");
      // `fireEvent` answers false when a handler takes the key away from the field.
      expect(fireEvent.keyDown(input, { key: "ż", code: "KeyZ", altKey: true })).toBe(true);
      expect(screen.getByTestId("file-viewer-text")).not.toHaveAttribute("data-wrap");
    });

    it("Should add the selected lines to a chat with their source text", async () => {
      stubText();
      const addToChat = vi.fn();
      const { container } = renderPane(
        <FilesAddToChatContext value={addToChat}>
          <FileViewerPane root={ROOT} target={fileViewerTarget("a.ts")} />
        </FilesAddToChatContext>
      );
      await screen.findByTestId("file-viewer-text");
      const line = (number: number) =>
        container
          .querySelector("diffs-container")
          ?.shadowRoot?.querySelector<HTMLElement>(`[data-line="${number}"]`) ?? null;
      await waitFor(() => expect(line(3)).not.toBeNull());
      // jsdom has no layout and no selection in a shadow root.
      const rects = vi
        .spyOn(Element.prototype, "getBoundingClientRect")
        .mockImplementation(function (this: Element) {
          const row = Number(this.getAttribute("data-line") ?? 0);
          return row > 0 ? new DOMRect(60, row * 20, 500, 20) : new DOMRect(0, 0, 800, 400);
        });
      try {
        const range = document.createRange();
        range.setStart(line(2)!, 0);
        range.setEnd(line(3)!, line(3)!.childNodes.length);
        Object.defineProperty(line(2)!.getRootNode(), "getSelection", {
          configurable: true,
          value: () => ({ rangeCount: 1, isCollapsed: false, getRangeAt: () => range }),
        });
        fireEvent(document, new Event("selectionchange"));
        fireEvent.click(await screen.findByRole("button", { name: "Add to chat" }));
      } finally {
        rects.mockRestore();
      }
      expect(addToChat).toHaveBeenCalledExactlyOnceWith({
        root: ROOT,
        path: "a.ts",
        lines: { start: 2, end: 3, text: "second line\nthird" },
      });
    });

    it("Should go to a line and column with Ctrl+G and report a line past the end", async () => {
      stubText();
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("a.ts")} />);
      const viewer = await screen.findByTestId("file-viewer-focus");
      const open = async () => {
        fireEvent.keyDown(viewer, { key: "g", code: "KeyG", ctrlKey: true });
        const input = await screen.findByTestId("viewer-line-input");
        expect(input).toHaveFocus();
        return input;
      };
      let input = await open();
      fireEvent.change(input, { target: { value: "2:x" } });
      expect(input).toHaveAttribute("aria-invalid", "true");
      fireEvent.keyDown(input, { key: "Enter" });
      expect(input).toBeInTheDocument();

      fireEvent.change(input, { target: { value: "2:3" } });
      fireEvent.keyDown(input, { key: "Enter" });
      const code = screen.getByTestId("file-viewer-text");
      expect(screen.queryByTestId("viewer-line-bar")).toBeNull();
      expect(viewer).toHaveFocus();
      expect(code).toHaveAttribute("data-highlighted-line", "2");
      expect(code).toHaveAttribute("data-find-active-line", "2");

      input = await open();
      fireEvent.change(input, { target: { value: "99" } });
      fireEvent.keyDown(input, { key: "Enter" });
      expect(code).toHaveAttribute("data-highlighted-line", "3");
      expect(screen.getByText("Line 99 is past the end (3 lines)")).toBeInTheDocument();

      // Find and Go to line share one place, so opening one closes the other.
      await open();
      fireEvent.keyDown(viewer, { key: "f", code: "KeyF", metaKey: true });
      expect(await screen.findByTestId("viewer-find-bar")).toBeInTheDocument();
      expect(screen.queryByTestId("viewer-line-bar")).toBeNull();
    });

    it("Should show the source for Go to line without changing the remembered mode", async () => {
      stubText();
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("notes.md")} />);
      await screen.findByTestId("file-viewer-markdown-preview");
      await userEvent.click(screen.getByRole("button", { name: "More actions" }));
      await userEvent.click(await screen.findByTestId("file-viewer-go-to-line"));
      const input = await screen.findByTestId("viewer-line-input");
      // The closing menu does not take the focus back from the input.
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
      expect(input).toHaveFocus();
      expect(screen.getByTestId("file-viewer-focus")).toHaveAttribute("data-mode", "source");
      expect(fileViewerModeStore.getSnapshot().context.byKind.markdown).toBe("preview");
    });

    it("Should reveal a folder from its breadcrumb and copy the relative path from the name", async () => {
      stubText();
      const writeText = vi.fn(async () => undefined);
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
      const onRevealFolder = vi.fn();
      renderPane(
        <FileViewerPane
          root={ROOT}
          target={fileViewerTarget("web/src/app/shell/main.ts")}
          onRevealFolder={onRevealFolder}
          history={<button type="button">Back</button>}
        />
      );
      await screen.findByTestId("file-viewer-text");
      const header = screen.getByTestId("file-viewer-header");
      expect(header).toHaveTextContent("app/shell/main.ts");
      expect(header.querySelector("button")).toHaveTextContent("Back");
      fireEvent.click(screen.getByRole("button", { name: "shell" }));
      expect(onRevealFolder).toHaveBeenLastCalledWith("web/src/app/shell");
      // The leading folders of a deep path sit behind "…".
      expect(screen.queryByRole("button", { name: "web" })).toBeNull();
      await userEvent.click(screen.getByRole("button", { name: "Folders of this file" }));
      await userEvent.click(await screen.findByRole("menuitem", { name: "web/src" }));
      expect(onRevealFolder).toHaveBeenLastCalledWith("web/src");
      fireEvent.click(screen.getByTestId("file-viewer-copy-path"));
      expect(writeText).toHaveBeenCalledWith("web/src/app/shell/main.ts");
    });

    it("Should leave a binary file through the default app, the file manager or a download", async () => {
      const openWith = vi.fn(async () => ({ status: "opened" as const }));
      window.compozyShell = {
        platform: "darwin",
        files: {
          openInEditor: vi.fn(),
          openWith,
          listOpenTargets: async () => [
            { id: "default", label: "Default app", kind: "default", supportsLine: false },
            { id: "finder", label: "Finder", kind: "reveal", supportsLine: false },
          ],
        },
      } as unknown as CompozyShellBridge;
      stubContent(() => content({ path: "out/a b.bin", kind: "binary", size: 2_400_000 }));
      const root: FilesRootRef = { kind: "workspace", workspaceId: "ws_1" };
      renderPane(<FileViewerPane root={root} target={fileViewerTarget("out/a b.bin")} />);
      await screen.findByText("Binary file");
      const download = screen.getByTestId("file-viewer-exit-download");
      const url = new URL(download.getAttribute("href") ?? "");
      expect(url.pathname).toBe("/api/workspaces/ws_1/files/raw/out/a%20b.bin");
      expect(url.searchParams.get("download")).toBe("1");
      expect(download).toHaveAttribute("download", "a b.bin");
      const binary = within(screen.getByTestId("file-viewer-binary"));
      fireEvent.click(await binary.findByRole("button", { name: "Open in default app" }));
      await waitFor(() =>
        expect(openWith).toHaveBeenCalledWith({
          target: "default",
          path: "/repo/out/a b.bin",
          roots: ["/repo", "/repo"],
        })
      );
      const reveal = await binary.findByRole("button", { name: "Reveal in Finder" });
      await waitFor(() => expect(reveal).toBeEnabled());
      fireEvent.click(reveal);
      await waitFor(() =>
        expect(openWith).toHaveBeenLastCalledWith(expect.objectContaining({ target: "finder" }))
      );
      localStorage.removeItem("compozy.open-target");
    });

    it("Should offer no download while a file is sensitive", async () => {
      stubContent(() => content({ path: ".env", kind: "sensitive", size: 12, sensitive: true }));
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget(".env")} />);
      await screen.findByText("Sensitive file");
      expect(screen.queryByTestId("file-viewer-exit-download")).toBeNull();
    });
  });

  describe("Find in file", () => {
    // 17 `foo` matches spread over 20,000 lines; the third sits on line 12,000.
    const FOO_LINES = [
      10,
      4_000,
      12_000,
      ...Array.from({ length: 14 }, (_, i) => 15_000 + i * 300),
    ];
    function longText(): string {
      const foo = new Set(FOO_LINES);
      return Array.from({ length: 20_000 }, (_, index) =>
        foo.has(index + 1) ? `const foo${index + 1} = ${index + 1};` : `const bar${index + 1} = 0;`
      ).join("\n");
    }
    function renderedLine(container: HTMLElement, line: number): HTMLElement | null {
      const host = container.querySelector("diffs-container");
      return host?.shadowRoot?.querySelector<HTMLElement>(`[data-line="${line}"]`) ?? null;
    }
    function stubLongFile() {
      stubContent(() =>
        content({ path: "big.ts", kind: "text", size: 400_000, text: longText(), revision: "r1" })
      );
    }

    it("Should keep the search text and current match when the language changes", async () => {
      stubLongFile();
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("big.ts")} />);
      const viewer = await screen.findByTestId("file-viewer-focus");
      viewer.focus();
      fireEvent.keyDown(viewer, { key: "f", code: "KeyF", metaKey: true });
      const input = await screen.findByTestId("viewer-find-input");
      fireEvent.change(input, { target: { value: "foo" } });
      await screen.findByText("1 of 17");
      const previous = getLocalePreference();
      try {
        act(() => {
          setLocalePreference("pt-BR");
        });
        expect(input).toHaveValue("foo");
        expect(screen.getByText("1 de 17")).toBeInTheDocument();
      } finally {
        act(() => {
          setLocalePreference(previous);
        });
      }
    });
    // UT-094
    it("Should count matches over the full text and scroll an unrendered match into view", async () => {
      stubLongFile();
      const scrollTo = vi.spyOn(Element.prototype, "scrollTo");
      const view = renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("big.ts")} />);
      const viewer = await screen.findByTestId("file-viewer-focus");
      expect(renderedLine(view.container, 12_000)).toBeNull();

      viewer.focus();
      fireEvent.keyDown(viewer, { key: "f", code: "KeyF", metaKey: true });
      const input = await screen.findByTestId("viewer-find-input");
      expect(input).toHaveFocus();
      fireEvent.change(input, { target: { value: "foo" } });
      expect(screen.getByTestId("viewer-find-count")).toHaveTextContent("1 of 17");
      fireEvent.keyDown(input, { key: "Enter" });
      fireEvent.keyDown(input, { key: "Enter" });
      expect(screen.getByTestId("viewer-find-count")).toHaveTextContent("3 of 17");

      const code = view.container.querySelector("[data-slot='code-viewer']");
      expect(code).toHaveAttribute("data-find-matches", "17");
      expect(code).toHaveAttribute("data-find-active-line", "12000");
      await waitFor(() => expect(renderedLine(view.container, 12_000)).not.toBeNull());
      const scrolledTo = scrollTo.mock.calls.map(
        ([options]) => (options as ScrollToOptions).top ?? 0
      );
      expect(Math.max(...scrolledTo)).toBeGreaterThan(0);

      fireEvent.keyDown(input, { key: "Enter", shiftKey: true });
      expect(screen.getByTestId("viewer-find-count")).toHaveTextContent("2 of 17");
      fireEvent.keyDown(input, { key: "Escape" });
      expect(screen.queryByTestId("viewer-find-bar")).toBeNull();
      expect(viewer).toHaveFocus();
      scrollTo.mockRestore();
    });

    it("Should step with Cmd+G from the code while find is open, and keep Ctrl+G for Go to line", async () => {
      stubLongFile();
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("big.ts")} />);
      const viewer = await screen.findByTestId("file-viewer-focus");
      viewer.focus();
      fireEvent.keyDown(viewer, { key: "f", code: "KeyF", metaKey: true });
      const input = await screen.findByTestId("viewer-find-input");
      fireEvent.change(input, { target: { value: "foo" } });
      const count = screen.getByTestId("viewer-find-count");

      expect(fireEvent.keyDown(viewer, { key: "g", code: "KeyG", metaKey: true })).toBe(false);
      expect(count).toHaveTextContent("2 of 17");
      const back = { key: "G", code: "KeyG", metaKey: true, shiftKey: true };
      fireEvent.keyDown(input, back);
      fireEvent.keyDown(input, back);
      expect(count).toHaveTextContent("17 of 17");
      // The input method uses these two to end a composition.
      fireEvent.keyDown(input, { key: "Enter", isComposing: true });
      fireEvent.keyDown(input, { key: "Escape", isComposing: true });
      expect(count).toHaveTextContent("17 of 17");

      fireEvent.keyDown(viewer, { key: "g", code: "KeyG", ctrlKey: true });
      expect(screen.queryByTestId("viewer-find-bar")).toBeNull();
      expect(screen.getByTestId("viewer-line-input")).toBeInTheDocument();
    });

    // UT-095
    it("Should leave Cmd+F to the browser while the viewer is not focused", async () => {
      stubLongFile();
      renderPane(<FileViewerPane root={ROOT} target={fileViewerTarget("big.ts")} />);
      const viewer = await screen.findByTestId("file-viewer-focus");
      const outside = fireEvent.keyDown(document.body, { key: "f", code: "KeyF", metaKey: true });
      expect(outside).toBe(true);
      expect(screen.queryByTestId("viewer-find-bar")).toBeNull();

      const inside = fireEvent.keyDown(viewer, { key: "f", code: "KeyF", metaKey: true });
      expect(inside).toBe(false);
      expect(screen.getByTestId("viewer-find-bar")).toBeInTheDocument();
    });

    it("Should open pre-filled from Search at the opened line's match and note truncation", async () => {
      stubContent(() =>
        content({
          path: "big.ts",
          kind: "text",
          size: 2 * 1024 * 1024,
          text: longText(),
          truncated: true,
        })
      );
      renderPane(
        <FileViewerPane
          root={ROOT}
          target={fileViewerTarget("big.ts", 4_000, { query: "FOO", matchCase: false })}
        />
      );
      expect(await screen.findByTestId("viewer-find-input")).toHaveValue("FOO");
      expect(screen.getByTestId("viewer-find-count")).toHaveTextContent("2 of 17");
      expect(screen.getByTestId("viewer-find-truncated")).toHaveTextContent(
        "Searching the first 1 MB"
      );
      fireEvent.click(screen.getByRole("button", { name: "Match case" }));
      expect(screen.getByTestId("viewer-find-count")).toHaveTextContent("No results");
      expect(screen.getByTestId("viewer-find-input")).toHaveAttribute("aria-invalid", "true");
    });

    // US-014.AC-4. Invariant: ↑/↓ in the Search results open each match in turn, and the seeded
    // find bar of the opened file never takes focus from the results list.
    it("Should keep stepping Search results with ↑/↓ while each match opens seeded", async () => {
      const text = ["const foo = 1;", "bar();", "foo();", "baz();"].join("\n");
      stubContent(url =>
        content({ path: url.searchParams.get("path"), kind: "text", size: 40, text })
      );
      const match = (line: number) => ({
        line,
        column: 1,
        text: line === 1 ? "const foo = 1;" : "foo();",
        ranges: [[line === 1 ? 6 : 0, line === 1 ? 9 : 3]],
      });
      const files = [
        { path: "a.ts", matches: [match(1), match(3)] },
        { path: "b.ts", matches: [match(3)] },
      ] as unknown as FileSearchFile[];
      function Harness() {
        const [target, setTarget] = useState<FileViewerTarget | null>(null);
        return (
          <>
            <FilesSearchResults
              files={files}
              dimmed={false}
              onOpenMatch={(file, hit) =>
                setTarget(fileViewerTarget(file.path, hit.line, { query: "foo", matchCase: false }))
              }
            />
            <FileViewerPane root={ROOT} target={target} />
          </>
        );
      }
      renderPane(<Harness />);
      const results = screen.getByTestId("files-search-results");
      results.focus();
      const press = async (key: string, path: string, count: string) => {
        fireEvent.keyDown(document.activeElement ?? document.body, { key });
        await waitFor(() =>
          expect(screen.getByTestId("viewer-find-count")).toHaveTextContent(count)
        );
        expect(screen.getByTestId("file-viewer-header")).toHaveTextContent(path);
        expect(results).toHaveFocus();
      };
      await press("ArrowDown", "a.ts", "1 of 2");
      await press("ArrowDown", "a.ts", "2 of 2");
      await press("ArrowDown", "b.ts", "2 of 2");
      // Both files hold the same text, so b.ts line 3 is its second `foo`.
      // The last match is a boundary: ↓ stays on it, ↑ steps back.
      await press("ArrowDown", "b.ts", "2 of 2");
      await press("ArrowUp", "a.ts", "2 of 2");
      expect(screen.getByTestId("viewer-find-input")).not.toHaveFocus();
    });
  });
});
