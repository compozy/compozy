import { LocaleProvider } from "@compozy/i18n/react";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { disposeHighlighter, preloadHighlighter } from "@pierre/diffs";
import { afterEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { CodeHighlightPoolProvider } from "../code-highlight-pool";
import { CodeViewer } from "../code-viewer";
import { countLines, resolveTargetLine } from "../code-viewer-lines";
import { FileImagePreview } from "../file-image-preview";
import {
  FIND_DIRECT_PAINT_LIMIT,
  FIND_PAINT_BUDGET,
  FIND_WINDOW_MARGIN,
  matchesInWindow,
  visibleCharWindow,
} from "../find-highlight-window";
import { delimiterForPath, parseDelimited } from "../delimited-text";
import { FileHtmlLivePreview } from "../file-html-live-preview";
import { FileHtmlPreview } from "../file-html-preview";
import { prepareHtmlPreview } from "../html-preview-document";
import { FileMediaPreview } from "../file-media-preview";
import { FileNotebookPreview } from "../file-notebook-preview";
import { FileTablePreview } from "../file-table-preview";
import { imageDataUrl } from "../image-data-url";
import { parseNotebook } from "../notebook-model";
import { PIERRE_CODE_THEMES } from "../pierre-theme";
import { revealRange } from "../reveal-range";

function sourceText(lines: number): string {
  return Array.from({ length: lines }, (_, index) => `const line${index + 1} = ${index + 1};`).join(
    "\n"
  );
}

function renderedLine(container: HTMLElement, line: number): HTMLElement | null {
  const host = container.querySelector("diffs-container");
  return host?.shadowRoot?.querySelector<HTMLElement>(`[data-line="${line}"]`) ?? null;
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe("CodeViewer", () => {
  // UT-041
  it("Should scroll the target line into view and mark it highlighted", async () => {
    const scrollTo = vi.spyOn(Element.prototype, "scrollTo");
    const { container } = render(
      <CodeViewer path="internal/a.go" text={sourceText(312)} targetLine={42} />
    );

    const viewer = container.querySelector('[data-slot="code-viewer"]');
    expect(viewer).toHaveAttribute("data-highlighted-line", "42");
    await waitFor(() => expect(renderedLine(container, 42)).toHaveAttribute("data-selected-line"));
    expect(renderedLine(container, 41)).not.toHaveAttribute("data-selected-line");
    const scrolledTo = scrollTo.mock.calls.map(
      ([options]) => (options as ScrollToOptions).top ?? 0
    );
    expect(Math.max(...scrolledTo)).toBeGreaterThan(0);
    expect(container.querySelector('[data-slot="code-viewer-past-end"]')).toBeNull();
  });

  // Invariant: the keyboard reaches the scroller, so the arrow and Page keys scroll the file.
  it("Should make the scrolling code a tab stop named after the open file", async () => {
    const { rerender } = render(<CodeViewer path="internal/a.go" text={sourceText(312)} />);
    await userEvent.tab();
    expect(screen.getByRole("group", { name: "internal/a.go" })).toHaveFocus();
    rerender(<CodeViewer path="internal/b.go" text={sourceText(40)} />);
    expect(screen.getByRole("group", { name: "internal/b.go" })).toHaveFocus();
  });

  // UT-042
  it("Should show the past-the-end notice and highlight the last line", async () => {
    const { container, getByRole } = render(
      <CodeViewer path="internal/a.go" text={sourceText(312)} targetLine={420} />
    );

    expect(getByRole("status")).toHaveTextContent(
      "Line 420 is past the end of this file. Showing line 312."
    );
    expect(container.querySelector('[data-slot="code-viewer"]')).toHaveAttribute(
      "data-highlighted-line",
      "312"
    );
    await waitFor(() => expect(renderedLine(container, 312)).toHaveAttribute("data-selected-line"));
  });

  it("Should scroll the active find match into view without selecting its line", async () => {
    const scrollTo = vi.spyOn(Element.prototype, "scrollTo");
    const findMatches = [
      { line: 3, start: 6, end: 11 },
      { line: 280, start: 6, end: 13 },
    ];
    const { container } = render(
      <CodeViewer
        path="internal/a.go"
        text={sourceText(312)}
        findMatches={findMatches}
        activeFindMatch={1}
      />
    );
    const viewer = container.querySelector('[data-slot="code-viewer"]');
    expect(viewer).toHaveAttribute("data-find-matches", "2");
    expect(viewer).toHaveAttribute("data-find-active-line", "280");
    await waitFor(() => expect(renderedLine(container, 280)).not.toBeNull());
    expect(renderedLine(container, 280)).not.toHaveAttribute("data-selected-line");
    const scrolledTo = scrollTo.mock.calls.map(
      ([options]) => (options as ScrollToOptions).top ?? 0
    );
    expect(Math.max(...scrolledTo)).toBeGreaterThan(0);
  });

  // Invariant: a match paints only while its registered highlight and the rule of the shadow root
  // are both on. With no search, the host is not marked and the browser computes no highlight style.
  // Boundary: jsdom has no CSS Custom Highlight API, so the registry is a stand-in.
  it("Should turn the find highlight rules on only while the viewer has matches", async () => {
    onTestFinished(() => void vi.unstubAllGlobals());
    const highlights = new Map<string, unknown>();
    vi.stubGlobal("CSS", { highlights });
    vi.stubGlobal("Highlight", class {});
    const view = (findMatches?: { line: number; start: number; end: number }[]) => (
      <CodeViewer path="internal/a.go" text={sourceText(40)} findMatches={findMatches} />
    );
    const { container, rerender } = render(view());
    const host = () => container.querySelector("diffs-container");
    await waitFor(() => expect(renderedLine(container, 1)).not.toBeNull());
    expect(host()).not.toHaveAttribute("data-find-highlights");

    rerender(view([{ line: 1, start: 6, end: 11 }]));
    await waitFor(() => expect(host()).toHaveAttribute("data-find-highlights"));
    expect(highlights.size).toBeGreaterThan(0);

    rerender(view([]));
    await waitFor(() => expect(host()).not.toHaveAttribute("data-find-highlights"));
    expect(highlights.size).toBe(0);
  });

  // The worker is the I/O boundary: a stand-in that never answers keeps the pool loading.
  const inertWorker = () =>
    ({
      postMessage() {},
      addEventListener() {},
      removeEventListener() {},
      terminate() {},
    }) as unknown as Worker;

  // Invariant: the viewer is never blank while the highlighter loads (US-003): the lines paint
  // as plain text with line numbers first, and the highlighted view replaces them.
  // Cold state: Pierre's shared highlighter and its themes are not loaded when the viewer mounts,
  // so Pierre waits for its theme and the viewer paints the plain lines itself.
  it("Should paint plain numbered lines while the highlight pool is not ready", async () => {
    await disposeHighlighter();
    const { container, unmount } = render(
      <CodeHighlightPoolProvider workerFactory={inertWorker}>
        <CodeViewer path="internal/a.go" text={sourceText(312)} targetLine={200} />
      </CodeHighlightPoolProvider>
    );
    const plain = container.querySelector('[data-slot="code-viewer-plain"]');
    expect(plain).not.toBeNull();
    const target = plain?.querySelector('[data-line="200"]');
    expect(target).toHaveTextContent("200const line200 = 200;");
    expect(target).toHaveAttribute("data-target-line", "true");
    expect(plain?.querySelector('[data-line="1"]')).toBeNull();
    expect(renderedLine(container, 200)).toBeNull();
    unmount();
  });

  // Invariant: with its theme loaded and the pool still not ready, Pierre paints the lines itself
  // (Pierre 1.7), with the line number and the target marked, and the viewer's plain paint is gone.
  it("Should paint the target line from Pierre once its theme is loaded", async () => {
    await preloadHighlighter({
      themes: [PIERRE_CODE_THEMES.dark, PIERRE_CODE_THEMES.light],
      langs: ["text"],
      preferredHighlighter: "shiki-js",
    });
    const { container, unmount } = render(
      <CodeHighlightPoolProvider workerFactory={inertWorker}>
        <CodeViewer path="internal/a.go" text={sourceText(312)} targetLine={200} />
      </CodeHighlightPoolProvider>
    );
    await waitFor(() => expect(renderedLine(container, 200)).toHaveAttribute("data-selected-line"));
    expect(renderedLine(container, 200)).toHaveTextContent("const line200 = 200;");
    const shadow = container.querySelector("diffs-container")?.shadowRoot;
    expect(shadow?.querySelector('[data-column-number="200"]')).toHaveTextContent("200");
    expect(container.querySelector('[data-slot="code-viewer-plain"]')).toBeNull();
    unmount();
  });

  // Invariant: the current match is in the DOM, so it can paint and scroll into view, even past
  // the point where Pierre cuts a long line behind its "Show full line" button.
  // Boundary: jsdom has no CSS Custom Highlight API, so the registry is a stand-in that keeps
  // the ranges of each highlight.
  it("Should show the whole long line that holds the current find match", async () => {
    onTestFinished(() => void vi.unstubAllGlobals());
    const highlights = new Map<string, { ranges: Range[] }>();
    vi.stubGlobal("CSS", { highlights });
    vi.stubGlobal(
      "Highlight",
      class {
        ranges: Range[];
        constructor(...ranges: Range[]) {
          this.ranges = ranges;
        }
      }
    );
    const text = ["const a = 1;", `${"x".repeat(1_500)}needle`, "const b = 2;"].join("\n");
    const { container } = render(
      <CodeViewer
        path="bundle.min.js"
        text={text}
        findMatches={[{ line: 2, start: 1_500, end: 1_506 }]}
        activeFindMatch={0}
      />
    );
    await waitFor(() => expect(renderedLine(container, 2)?.textContent).toContain("needle"));
    expect(container.querySelector('[data-slot="code-viewer"]')).toHaveAttribute(
      "data-find-active-line",
      "2"
    );
    const active = () =>
      [...highlights].find(([name]) => name.startsWith("cz-find-active-"))?.[1].ranges ?? [];
    await waitFor(() => expect(active().map(range => range.toString())).toEqual(["needle"]));
  });

  // Invariant: Pierre's text in the viewer follows the viewer's locale. A locale change updates
  // the open viewer in place: the view stays on the current match, which stays current.
  it("Should name the full-line control in the viewer's locale and switch it in place", async () => {
    const lines = sourceText(312).split("\n");
    lines[280] = `${"x".repeat(1_500)}needle`;
    const view = (locale: "en" | "pt-BR") => (
      <LocaleProvider locale={locale}>
        <CodeViewer
          path="internal/a.go"
          text={lines.join("\n")}
          findMatches={[{ line: 280, start: 6, end: 13 }]}
          activeFindMatch={0}
        />
      </LocaleProvider>
    );
    const { container, rerender } = render(view("en"));
    const fullLineControl = () =>
      renderedLine(container, 281)?.querySelector("[data-expand-line]") ?? null;
    await waitFor(() => expect(fullLineControl()).toHaveAttribute("aria-label", "Show full line"));

    rerender(view("pt-BR"));
    await waitFor(() =>
      expect(fullLineControl()).toHaveAttribute("aria-label", "Mostrar a linha inteira")
    );
    expect(renderedLine(container, 280)).not.toBeNull();
    expect(container.querySelector('[data-slot="code-viewer"]')).toHaveAttribute(
      "data-find-active-line",
      "280"
    );
  });

  it("Should replace the plain paint once the highlighted view renders", async () => {
    const { container } = render(<CodeViewer path="internal/a.go" text={sourceText(40)} />);
    await waitFor(() => expect(renderedLine(container, 1)).not.toBeNull());
    expect(container.querySelector('[data-slot="code-viewer-plain"]')).toBeNull();
  });

  // Invariant: the action of a selection names the selected source lines from the rows, waits for
  // the end of the selection, never covers it, and goes away with Escape. Boundary: jsdom has no
  // layout and no shadow selection, so both are stubbed.
  describe("Selection action", () => {
    async function renderSelectable(viewHeight = 400, text = sourceText(40)) {
      const onAdd = vi.fn();
      // The viewer reads its height once, when it mounts, and renders only the rows near the view.
      // The layout must be in place before that: without a height, only lines 1 to 10 exist.
      // Lines are 20 px high, the first one at the top of the viewer.
      vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (
        this: Element
      ) {
        const line = Number(this.getAttribute("data-line") ?? 0);
        return line > 0
          ? new DOMRect(60, (line - 1) * 20, 500, 20)
          : new DOMRect(0, 0, 800, viewHeight);
      });
      const { container } = render(
        <CodeViewer
          path="internal/a.go"
          text={text}
          selectionAction={(selection, dismiss) => (
            <button
              type="button"
              onClick={() => {
                onAdd(selection);
                dismiss();
              }}
            >
              Add
            </button>
          )}
        />
      );
      await waitFor(() => expect(renderedLine(container, 12)).not.toBeNull());
      const source = container.querySelector<HTMLElement>('[data-slot="code-viewer-source"]')!;
      /** Selects from the start of `from` to the start of `to`. */
      const select = (from: number, to: number) => {
        const range = document.createRange();
        range.setStart(renderedLine(container, from)!, 0);
        range.setEnd(renderedLine(container, to)!, 0);
        Object.defineProperty(
          container.querySelector("diffs-container")!.shadowRoot!,
          "getSelection",
          {
            configurable: true,
            value: () => ({ rangeCount: 1, isCollapsed: false, getRangeAt: () => range }),
          }
        );
      };
      const press = (type: "pointerdown" | "pointerup", target: Element = source) =>
        act(() => {
          target.dispatchEvent(new MouseEvent(type, { bubbles: true, composed: true, button: 0 }));
        });
      return { container, onAdd, press, select, source };
    }

    it("Should offer the selected lines once the selection ends, and end it with its use", async () => {
      const { onAdd, press, select } = await renderSelectable();
      press("pointerdown");
      select(5, 8);
      fireEvent(document, new Event("selectionchange"));
      expect(screen.queryByRole("button", { name: "Add" })).toBeNull();

      press("pointerup");
      fireEvent.click(await screen.findByRole("button", { name: "Add" }));
      // The selection stops before the first character of line 8.
      expect(onAdd).toHaveBeenCalledExactlyOnceWith({ startLine: 5, endLine: 7 });
      expect(screen.queryByRole("button", { name: "Add" })).toBeNull();
    });

    it("Should count a blank line only when the selection goes past it", async () => {
      const text = sourceText(40).replace("const line8 = 8;", "");
      const { onAdd, press, select } = await renderSelectable(400, text);
      for (const [to, endLine] of [
        [8, 7],
        [9, 8],
      ] as const) {
        press("pointerdown");
        select(5, to);
        press("pointerup");
        fireEvent.click(await screen.findByRole("button", { name: "Add" }));
        expect(onAdd).toHaveBeenLastCalledWith({ startLine: 5, endLine });
      }
    });

    it("Should keep the line where a drag started, but not the line of a click before a keyboard selection", async () => {
      const { container, onAdd, press, select, source } = await renderSelectable();
      /** Presses on a line, then takes its row away as the viewer does when it scrolls far. */
      const pressAndLeave = (line: number) => {
        const row = renderedLine(container, line)!;
        press("pointerdown", row);
        row.removeAttribute("data-line");
      };
      pressAndLeave(12);
      press("pointerup");
      fireEvent.keyDown(source, { key: "ArrowDown", shiftKey: true });
      select(5, 8);
      fireEvent(document, new Event("selectionchange"));
      fireEvent.click(await screen.findByRole("button", { name: "Add" }));
      expect(onAdd).toHaveBeenLastCalledWith({ startLine: 5, endLine: 7 });

      pressAndLeave(11);
      select(5, 8);
      press("pointerup");
      // The keyboard extends this selection: it still starts at line 11.
      fireEvent.keyDown(source, { key: "ArrowDown", shiftKey: true });
      fireEvent.click(await screen.findByRole("button", { name: "Add" }));
      expect(onAdd).toHaveBeenLastCalledWith({ startLine: 5, endLine: 11 });
    });

    it("Should sit above the selection, below it at the top, and under the code when it fills the view", async () => {
      const place = async (from: number, to: number, height?: number) => {
        const { press, select, source } = await renderSelectable(height);
        press("pointerdown");
        select(from, to);
        press("pointerup");
        await screen.findByRole("button", { name: "Add" });
        const slot = source.querySelector<HTMLElement>(
          '[data-slot="code-viewer-selection-action"]'
        )!;
        const found = { top: slot.style.top, docked: slot.hasAttribute("data-docked") };
        cleanup();
        vi.restoreAllMocks();
        return found;
      };
      // Line 5 starts at 80 px, and the action's row takes 40 px.
      expect(await place(5, 8)).toEqual({ top: "46px", docked: false });
      // Lines 1 to 3 end at 60 px.
      expect(await place(1, 4)).toEqual({ top: "66px", docked: false });
      expect(await place(1, 11, 200)).toEqual({ top: "", docked: true });
    });

    it("Should hide on Escape until the selection changes", async () => {
      const { press, select, source } = await renderSelectable();
      press("pointerdown");
      select(5, 8);
      press("pointerup");
      await screen.findByRole("button", { name: "Add" });
      const onEscape = vi.fn();
      document.addEventListener("keydown", onEscape);
      onTestFinished(() => document.removeEventListener("keydown", onEscape));

      fireEvent.keyDown(source, { key: "Escape" });
      expect(screen.queryByRole("button", { name: "Add" })).toBeNull();
      // This Escape is spent: Find or a dialog behind the viewer does not see it.
      expect(onEscape).not.toHaveBeenCalled();

      select(5, 9);
      fireEvent(document, new Event("selectionchange"));
      expect(await screen.findByRole("button", { name: "Add" })).toBeInTheDocument();
    });
  });

  // Invariant: a refresh of the open file keeps the reader's place; only a new jump scrolls.
  it("Should keep the scroll on a content refresh and scroll again on a new target key", async () => {
    const scrollTo = vi.spyOn(Element.prototype, "scrollTo");
    const furthest = () =>
      Math.max(0, ...scrollTo.mock.calls.map(([to]) => (to as ScrollToOptions).top ?? 0));
    const view = (text: string, targetKey: number) => (
      <CodeViewer path="internal/a.go" text={text} targetLine={280} targetKey={targetKey} />
    );
    const { container, rerender } = render(view(sourceText(312), 0));
    await waitFor(() => expect(renderedLine(container, 280)).not.toBeNull());
    expect(furthest()).toBeGreaterThan(0);

    // The reader scrolls back to the top; a wheel gesture ends the pending jump.
    const scroller = container.querySelector("diffs-container")?.closest(".overflow-auto");
    if (!scroller) throw new Error("Expected the code scroller");
    fireEvent.wheel(scroller);
    fireEvent.scroll(scroller);
    await waitFor(() => expect(renderedLine(container, 1)).not.toBeNull());
    scrollTo.mockClear();

    const refreshed = sourceText(312).replace("line1 =", "changed =");
    rerender(view(refreshed, 0));
    await waitFor(() => expect(renderedLine(container, 1)).toHaveTextContent("changed"));
    expect(furthest()).toBe(0);

    rerender(view(refreshed, 1));
    await waitFor(() => expect(furthest()).toBeGreaterThan(0));
  });

  // Invariant: the current match or column is visible even deep inside one long line.
  it("Should bring a range of a long line into view sideways, and down when wrapped", () => {
    const container = document.createElement("div");
    const code = document.createElement("div");
    code.setAttribute("data-code", "");
    const line = document.createElement("div");
    code.append(line);
    container.append(code);
    const box = (element: Element, rect: DOMRect) =>
      vi.spyOn(element, "getBoundingClientRect").mockReturnValue(rect);
    box(container, new DOMRect(0, 0, 400, 300));
    box(code, new DOMRect(0, 0, 400, 300));
    box(line, new DOMRect(0, 100, 9_000, 20));
    const range = document.createRange();
    const at = vi.spyOn(range, "getBoundingClientRect");

    at.mockReturnValue(new DOMRect(5_000, 100, 40, 20));
    expect(revealRange(container, line, range, false)).toBe(false);
    expect(code.scrollLeft).toBe(5_000 - (400 - 40) / 2);
    at.mockReturnValue(new DOMRect(180, 100, 40, 20));
    expect(revealRange(container, line, range, false)).toBe(true);

    box(line, new DOMRect(0, 100, 400, 4_000));
    at.mockReturnValue(new DOMRect(10, 2_000, 40, 20));
    expect(revealRange(container, line, range, true)).toBe(false);
    expect(container.scrollTop).toBe(2_000 - (300 - 20) / 2);
  });

  it("Should count lines without a phantom trailing line and clamp targets", () => {
    expect(countLines("a\nb\n")).toBe(2);
    expect(countLines("")).toBe(1);
    expect(resolveTargetLine(0, 10)).toEqual({ line: 1, pastEnd: false, requested: 1 });
    expect(resolveTargetLine(null, 10)).toBeNull();
  });
});

describe("FileImagePreview", () => {
  // UT-043
  it("Should render an SVG with a script only through an img data URL", () => {
    const svg = '<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script><rect/></svg>';
    const { container, getByRole } = render(
      <FileImagePreview data={btoa(svg)} mimeType="image/svg+xml" alt="logo.svg" />
    );

    const image = getByRole("img", { name: "logo.svg" });
    expect(image.getAttribute("src")).toMatch(/^data:image\/svg\+xml;base64,/);
    expect(container.querySelector("svg")).toBeNull();
    expect(container.querySelector("script")).toBeNull();
  });

  // US-004.AC-1: the preview names its dimensions, read from the decoded image.
  it("Should caption the preview with the loaded dimensions and the size", () => {
    const { getByRole, container } = render(
      <FileImagePreview data={btoa("png")} mimeType="image/png" alt="shot.png" meta="245 KB" />
    );
    const caption = () =>
      container.querySelector('[data-slot="file-image-preview-caption"]')?.textContent;
    expect(caption()).toBe("245 KB");
    const image = getByRole("img", { name: "shot.png" });
    Object.defineProperty(image, "naturalWidth", { value: 1280 });
    Object.defineProperty(image, "naturalHeight", { value: 720 });
    fireEvent.load(image);
    expect(caption()).toBe("1280 × 720 · 245 KB");
  });

  // Invariant: the image opens fitted; 100 % and the steps show its real pixels, Fit returns.
  it("Should zoom between fit, 100% and steps once the image has a size", () => {
    const { getByRole, queryByRole, container } = render(
      <FileImagePreview data={btoa("png")} mimeType="image/png" alt="shot.png" />
    );
    expect(queryByRole("button", { name: "Fit" })).toBeNull();
    const image = getByRole("img", { name: "shot.png" });
    Object.defineProperty(image, "naturalWidth", { value: 1280 });
    Object.defineProperty(image, "naturalHeight", { value: 720 });
    fireEvent.load(image);

    const zoom = () =>
      container.querySelector('[data-slot="file-image-preview"]')?.getAttribute("data-zoom");
    expect(zoom()).toBe("fit");
    expect(getByRole("button", { name: "Fit" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(getByRole("button", { name: "100%" }));
    expect(zoom()).toBe("1");
    expect(image).toHaveStyle({ width: "1280px", height: "720px" });
    fireEvent.click(getByRole("button", { name: "Zoom in" }));
    expect(zoom()).toBe("1.5");
    expect(image).toHaveStyle({ width: "1920px" });

    const viewport = getByRole("region", { name: "Image viewer: shot.png" });
    // A plain wheel scrolls; with Cmd or Ctrl it zooms and never reaches the page zoom.
    expect(fireEvent.wheel(viewport, { deltaY: -10 })).toBe(true);
    expect(zoom()).toBe("1.5");
    expect(fireEvent.wheel(viewport, { deltaY: -10, ctrlKey: true })).toBe(false);
    expect(Number(zoom())).toBeGreaterThan(1.5);
    fireEvent.keyDown(viewport, { key: "0" });
    expect(zoom()).toBe("fit");
  });

  // Invariant: zoom out never enlarges the image, also when it is fitted under the least zoom.
  it("Should keep a very large fitted image as it is on zoom out", () => {
    const resized: (() => void)[] = [];
    class Observer {
      constructor(callback: () => void) {
        resized.push(callback);
      }
      observe() {}
      unobserve() {}
      disconnect() {}
    }
    vi.stubGlobal("ResizeObserver", Observer);
    onTestFinished(() => void vi.unstubAllGlobals());
    const { getByRole, container } = render(
      <FileImagePreview data={btoa("png")} mimeType="image/png" alt="map.png" />
    );
    const image = getByRole("img", { name: "map.png" });
    Object.defineProperty(image, "naturalWidth", { value: 40_000 });
    Object.defineProperty(image, "naturalHeight", { value: 20_000 });
    vi.spyOn(image, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 800, 400));
    fireEvent.load(image);
    const zoom = () =>
      container.querySelector('[data-slot="file-image-preview"]')?.getAttribute("data-zoom");

    const viewport = getByRole("region", { name: "Image viewer: map.png" });
    fireEvent.click(getByRole("button", { name: "Zoom out" }));
    fireEvent.keyDown(viewport, { key: "-" });
    fireEvent.wheel(viewport, { deltaY: 10, ctrlKey: true });
    expect(zoom()).toBe("fit");
    act(() => resized.forEach(notify => notify()));
    expect(getByRole("button", { name: "Zoom out" })).toBeDisabled();
    fireEvent.click(getByRole("button", { name: "Zoom in" }));
    expect(zoom()).toBe("0.05");
  });

  // Invariant: a changed image takes the place of the old one without a reset of the reader's zoom.
  it("Should keep the zoom and the caption while a new version of the image loads", () => {
    const { getByRole, container, rerender } = render(
      <FileImagePreview src="/raw/shot.png?v=1" alt="shot.png" />
    );
    const image = getByRole("img", { name: "shot.png" });
    Object.defineProperty(image, "naturalWidth", { value: 1280 });
    Object.defineProperty(image, "naturalHeight", { value: 720 });
    fireEvent.load(image);
    fireEvent.click(getByRole("button", { name: "100%" }));

    rerender(<FileImagePreview src="/raw/shot.png?v=2" alt="shot.png" />);
    expect(getByRole("img", { name: "shot.png" })).toBe(image);
    expect(image).toHaveStyle({ width: "1280px" });
    expect(getByRole("button", { name: "100%" })).toHaveAttribute("aria-pressed", "true");
    expect(container.querySelector('[data-slot="file-image-preview-caption"]')).toHaveTextContent(
      "1280 × 720"
    );
  });

  it("Should render the fallback for a non-previewable type or a bad payload", () => {
    const { getByText } = render(
      <FileImagePreview data="AAAA" mimeType="text/html" alt="page" fallback={<p>No preview</p>} />
    );
    expect(getByText("No preview")).toBeInTheDocument();
    expect(imageDataUrl("image/png", "<svg>")).toBeNull();
  });

  // #1605: an image past the inline cap streams from a URL; a load failure shows the fallback.
  it("Should load a URL source and fall back when it fails to decode", () => {
    const { getByRole, getByText } = render(
      <FileImagePreview src="/api/raw/huge.png" alt="huge.png" fallback={<p>Too large</p>} />
    );
    const image = getByRole("img", { name: "huge.png" });
    expect(image.getAttribute("src")).toBe("/api/raw/huge.png");
    fireEvent.error(image);
    expect(getByText("Too large")).toBeInTheDocument();
  });
});

// #1605 previews. Invariant: each rendered form shows the file's data faithfully (CSV records,
// notebook cells and outputs) and an untrusted document never runs script or reaches the app.
describe("delimited text", () => {
  it("Should parse quoted delimiters, doubled quotes, embedded newlines, CRLF and a BOM", () => {
    const table = parseDelimited(
      '\uFEFFname,note\r\n"a, b","say ""hi"""\r\n"multi\nline",x\n',
      ","
    );
    expect(table.header).toEqual(["name", "note"]);
    expect(table.rows).toEqual([
      ["a, b", 'say "hi"'],
      ["multi\nline", "x"],
    ]);
    // A quoted empty field is a record, at the end of the text or alone.
    expect(parseDelimited('h\n""', ",").rows).toEqual([[""]]);
    expect(parseDelimited('""\n', ",")).toEqual({ header: [""], rows: [], columnCount: 1 });
  });

  it("Should pad ragged rows to the widest record and pick the delimiter by extension", () => {
    const table = parseDelimited("a\tb\n1\t2\t3\n4", "\t");
    expect(table.columnCount).toBe(3);
    expect(table.rows).toEqual([["1", "2", "3"], ["4"]]);
    expect(delimiterForPath("data/out.TSV")).toBe("\t");
    expect(delimiterForPath("data/out.csv")).toBe(",");
  });

  it("Should render the header row and report every record, or the empty state", () => {
    const { container, getAllByRole, rerender, getByText } = render(
      <FileTablePreview text={"id,name\n1,ada\n2,linus\n"} delimiter="," />
    );
    // The first header is the row-number gutter.
    expect(getAllByRole("columnheader").map(cell => cell.textContent)).toEqual(["", "id", "name"]);
    const table = container.querySelector('[data-slot="file-table-preview"]');
    expect(table?.getAttribute("data-row-count")).toBe("2");
    expect(table?.querySelector("table")?.getAttribute("aria-rowcount")).toBe("3");
    rerender(<FileTablePreview text="" delimiter="," empty={<p>No rows</p>} />);
    expect(getByText("No rows")).toBeInTheDocument();
  });

  it("Should make the scrolling table a named tab stop", async () => {
    render(<FileTablePreview aria-label="people.csv" text={"id,name\n1,ada\n"} delimiter="," />);
    await userEvent.tab();
    const scroller = screen.getByRole("group", { name: "people.csv" });
    expect(scroller).toHaveFocus();
    expect(scroller).toContainElement(screen.getByRole("table"));
  });
});

describe("FileTablePreview virtualization", () => {
  // Invariant: under the React Compiler, the rows in view render once the scroll container
  // has a size; the virtualizer's output is never frozen at its first, unmeasured render.
  it("Should render the rows in view once the container is measured", async () => {
    // TanStack Virtual sizes the viewport from the scroll element's client box.
    vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(280);
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(800);
    const text = ["id,name", ...Array.from({ length: 500 }, (_, i) => `${i},row ${i}`)].join("\n");
    const { container } = render(<FileTablePreview text={text} delimiter="," />);
    await waitFor(() =>
      expect(
        container.querySelectorAll('[data-slot="file-table-preview-row"]').length
      ).toBeGreaterThan(0)
    );
    const rendered = container.querySelectorAll('[data-slot="file-table-preview-row"]').length;
    expect(rendered).toBeLessThan(500);
  });
});

describe("FileHtmlPreview", () => {
  it("Should strip scripts, handlers, frames and forms and pin a no-script CSP and base", () => {
    const html =
      '<html><head><meta http-equiv="refresh" content="0;url=https://x.test"><base href="https://evil.test/"></head>' +
      '<body><script>alert(1)</script><img src="a.png" onerror="alert(2)"><iframe src="x"></iframe>' +
      '<form action="/api"><input></form><p>Hello</p></body></html>';
    const prepared = prepareHtmlPreview(
      html,
      "http://127.0.0.1:2323/api/workspaces/ws/files/raw/docs/"
    );
    const document = new DOMParser().parseFromString(prepared, "text/html");
    expect(document.querySelector("script, iframe, form, meta[http-equiv='refresh']")).toBeNull();
    expect(document.querySelector("img")?.hasAttribute("onerror")).toBe(false);
    expect(document.querySelectorAll("base")).toHaveLength(1);
    expect(document.querySelector("base")?.getAttribute("href")).toBe(
      "http://127.0.0.1:2323/api/workspaces/ws/files/raw/docs/"
    );
    const policy = document.head.firstElementChild;
    expect(policy?.getAttribute("http-equiv")).toBe("Content-Security-Policy");
    expect(policy?.getAttribute("content")).toContain("script-src 'none'");
    expect(policy?.getAttribute("content")).toContain("img-src data: http://127.0.0.1:2323");
    expect(document.body.textContent).toContain("Hello");
  });

  it("Should route element and CSS asset URLs through the resolver, keeping data URLs", () => {
    const base = "http://127.0.0.1:2323/api/workspaces/ws/files/raw/docs/";
    const prepared = prepareHtmlPreview(
      '<html><head><style>body { background: url("img/bg.png") } i { background: url(data:image/png;base64,AA) }</style></head>' +
        '<body><img src="a.png" srcset="a@2x.png 2x"><p style="background-image: url(../b.png)">x</p></body></html>',
      base,
      url => `${url}?scoped`
    );
    const document = new DOMParser().parseFromString(prepared, "text/html");
    expect(document.querySelector("img")?.getAttribute("src")).toBe(`${base}a.png?scoped`);
    expect(document.querySelector("img")?.hasAttribute("srcset")).toBe(false);
    expect(document.querySelector("style")?.textContent).toContain(
      `url("${base}img/bg.png?scoped")`
    );
    expect(document.querySelector("style")?.textContent).toContain("url(data:image/png;base64,AA)");
    expect(document.querySelector("p")?.getAttribute("style")).toContain(
      'url("http://127.0.0.1:2323/api/workspaces/ws/files/raw/b.png?scoped")'
    );
  });

  it("Should quote resolved CSS URLs whose path holds apostrophes and parentheses", () => {
    const base = "http://127.0.0.1:2323/raw/O'Reilly (1)/";
    const prepared = prepareHtmlPreview(
      "<html><head><style>a { background: url('img/a(2).png') } b { background: url( c.png ) }</style></head><body></body></html>",
      base,
      url => url
    );
    const css = new DOMParser().parseFromString(prepared, "text/html").querySelector("style");
    expect(css?.textContent).toContain(
      `url("http://127.0.0.1:2323/raw/O'Reilly%20(1)/img/a(2).png")`
    );
    expect(css?.textContent).toContain(`url("http://127.0.0.1:2323/raw/O'Reilly%20(1)/c.png")`);
  });

  it("Should frame the document with a sandbox that never allows scripts", () => {
    const { getByTitle } = render(<FileHtmlPreview html="<p>Hi</p>" title="index.html" />);
    const frame = getByTitle("index.html");
    expect(frame.getAttribute("sandbox")).toBe("allow-same-origin");
    expect(frame.getAttribute("srcdoc")).toContain("<p>Hi</p>");
  });
});

describe("FileHtmlLivePreview", () => {
  const frames = (container: HTMLElement) => [...container.querySelectorAll("iframe")];

  it("Should run the page in an opaque origin, without the app's origin or a referrer", () => {
    const { getByTitle } = render(<FileHtmlLivePreview src="/preview/a" title="index.html" />);
    const frame = getByTitle("index.html");
    expect(frame.getAttribute("sandbox")).toBe(
      "allow-scripts allow-forms allow-modals allow-downloads"
    );
    expect(frame.getAttribute("referrerpolicy")).toBe("no-referrer");
    expect(frame.hasAttribute("srcdoc")).toBe(false);
  });

  it("Should keep the old page on screen until the refreshed one loads", () => {
    const { container, rerender } = render(
      <FileHtmlLivePreview src="/preview/a" title="index.html" version={1} />
    );
    const [first] = frames(container);
    fireEvent.load(first!);
    rerender(<FileHtmlLivePreview src="/preview/a" title="index.html" version={1} />);
    expect(frames(container)).toEqual([first]);

    rerender(<FileHtmlLivePreview src="/preview/a" title="index.html" version={2} />);
    const [shown, pending] = frames(container);
    expect(shown).toBe(first);
    expect(shown?.hasAttribute("inert")).toBe(false);
    expect(pending?.hasAttribute("inert")).toBe(true);

    fireEvent.load(pending!);
    expect(frames(container)).toEqual([pending]);
    expect(pending?.hasAttribute("inert")).toBe(false);
  });

  it("Should show a refreshed page that never finishes loading after the time limit", () => {
    vi.useFakeTimers();
    try {
      const { container, rerender } = render(
        <FileHtmlLivePreview src="/preview/a" title="index.html" version={1} />
      );
      const [first] = frames(container);
      rerender(<FileHtmlLivePreview src="/preview/a" title="index.html" version={2} />);
      const pending = frames(container)[1];
      act(() => {
        vi.advanceTimersByTime(10_000);
      });
      expect(frames(container)).toEqual([pending]);
      expect(first?.isConnected).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should drop the page at once on a hard reload and report a later load of its own", () => {
    const onRevisit = vi.fn();
    const props = { src: "/preview/a", title: "index.html", onRevisit };
    const { container, rerender } = render(<FileHtmlLivePreview {...props} />);
    const [first] = frames(container);
    fireEvent.load(first!);
    rerender(<FileHtmlLivePreview {...props} reload={1} />);
    const [second, ...rest] = frames(container);
    expect(rest).toEqual([]);
    expect(second).not.toBe(first);

    fireEvent.load(second!);
    expect(onRevisit).not.toHaveBeenCalled();
    fireEvent.load(second!);
    expect(onRevisit).toHaveBeenCalledTimes(1);
  });

  it("Should tell its host that the keyboard entered the page", () => {
    vi.useFakeTimers();
    try {
      const onFocus = vi.fn();
      const { container } = render(
        <div onFocusCapture={onFocus}>
          <FileHtmlLivePreview src="/preview/a" title="index.html" />
        </div>
      );
      const [frame] = frames(container);
      // A click inside the page moves `activeElement` to the frame. A browser then blurs the window
      // and sends no `focusin`; jsdom sends one, which does not count here.
      frame!.focus();
      onFocus.mockClear();
      fireEvent.blur(window);
      act(() => {
        vi.advanceTimersByTime(0);
      });
      expect(onFocus).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("notebooks", () => {
  const NOTEBOOK = JSON.stringify({
    nbformat: 4,
    metadata: { language_info: { name: "python" } },
    cells: [
      { cell_type: "markdown", source: ["# Title\n", "Some *text*"] },
      {
        cell_type: "code",
        execution_count: 3,
        source: "print('hi')",
        outputs: [
          { output_type: "stream", name: "stdout", text: ["hi\n"] },
          {
            output_type: "display_data",
            data: { "image/png": "iVBORw0KGgo=\n", "text/plain": "<Figure>" },
          },
          { output_type: "execute_result", data: { "text/plain": ["42"] } },
          {
            output_type: "error",
            ename: "ValueError",
            evalue: "bad",
            traceback: ["\u001b[31mValueError\u001b[0m: bad"],
          },
        ],
      },
    ],
  });

  it("Should read cells and reduce each output to its richest safe form", () => {
    const notebook = parseNotebook(NOTEBOOK);
    expect(notebook?.language).toBe("python");
    expect(notebook?.cells[0]).toEqual({
      id: "cell-0",
      kind: "markdown",
      source: "# Title\nSome *text*",
    });
    const code = notebook?.cells[1];
    expect(code?.kind === "code" && code.executionCount).toBe(3);
    expect(code?.kind === "code" && code.outputs).toEqual([
      { id: "cell-1-output-0", kind: "text", text: "hi\n", stream: "stdout" },
      { id: "cell-1-output-1", kind: "image", mimeType: "image/png", data: "iVBORw0KGgo=" },
      { id: "cell-1-output-2", kind: "text", text: "42" },
      { id: "cell-1-output-3", kind: "error", name: "ValueError: bad", text: "ValueError: bad" },
    ]);
    // A rich HTML repr (a DataFrame) wins over its plain-text summary.
    const frame = parseNotebook(
      JSON.stringify({
        nbformat: 4,
        cells: [
          {
            cell_type: "code",
            source: "df",
            outputs: [
              {
                output_type: "execute_result",
                data: { "text/plain": "   a\n0  1", "text/html": "<table><td>1</td></table>" },
              },
            ],
          },
        ],
      })
    )?.cells[0];
    expect(frame?.kind === "code" && frame.outputs[0]).toMatchObject({ kind: "html" });
    expect(parseNotebook('{"cells": [')).toBeNull();
    expect(parseNotebook('{"nbformat": 4}')).toBeNull();
  });

  it("Should render the cells with their prompts, or the fallback for unreadable JSON", () => {
    const { container, getByText, rerender } = render(<FileNotebookPreview text={NOTEBOOK} />);
    expect(container.querySelectorAll('[data-slot="file-notebook-cell"]')).toHaveLength(2);
    expect(getByText("[3]:")).toBeInTheDocument();
    expect(container.querySelector('[data-error="true"]')?.textContent).toContain(
      "ValueError: bad"
    );
    rerender(<FileNotebookPreview text="not json" fallback={<p>Unreadable</p>} />);
    expect(getByText("Unreadable")).toBeInTheDocument();
  });
});

describe("FileMediaPreview", () => {
  it("Should stream the source with native controls and fall back when it cannot play", () => {
    const { container, getByText } = render(
      <FileMediaPreview
        kind="video"
        src="/api/raw/demo.mp4"
        title="demo.mp4"
        fallback={<p>Binary</p>}
      />
    );
    const video = container.querySelector("video");
    expect(video?.getAttribute("src")).toBe("/api/raw/demo.mp4");
    expect(video?.hasAttribute("controls")).toBe(true);
    fireEvent.error(video as HTMLVideoElement);
    expect(getByText("Binary")).toBeInTheDocument();
  });
});

// Perf audit P-4. Invariant: Find never registers a highlight range per match on a pathological
// line, and never measures ranges deep inside it. A minified line's 10,000 matches paint only the
// ones in the viewport's character window, capped by the paint budget.
describe("find highlight window", () => {
  const view = { top: 0, bottom: 600, left: 0, right: 800 };
  const starts = Array.from({ length: 10_000 }, (_, index) => index * 100);

  it("Should map the viewport to the visible characters of a scrolled long line", () => {
    // 8 px glyphs, scrolled 40,000 px: characters 5,000..5,100 are on screen.
    const line = { top: 100, bottom: 120, left: -40_000, right: 8_000_000 };
    const window = visibleCharWindow({ line, view, charWidth: 8, length: 1_000_000, wrap: false });
    expect(window).toEqual([5_000 - FIND_WINDOW_MARGIN, 5_100 + FIND_WINDOW_MARGIN]);
  });

  it("Should map visible rows of a wrapped long line to characters", () => {
    // 100 glyphs per row, 20 px rows, the viewport shows rows 50..80.
    const line = { top: -1_000, bottom: 199_000, left: 0, right: 800 };
    const [from, to] = visibleCharWindow({
      line,
      view,
      charWidth: 8,
      length: 1_000_000,
      wrap: true,
    });
    expect(from).toBe(5_000 - FIND_WINDOW_MARGIN);
    expect(to).toBe(8_100 + FIND_WINDOW_MARGIN);
  });

  it("Should paint only the window's matches of a 10,000-match line, within the budget", () => {
    const painted = matchesInWindow(starts, [500_000, 510_000], FIND_PAINT_BUDGET);
    expect(painted[0]).toBe(5_000);
    expect(painted.at(-1)).toBe(5_099);
    expect(matchesInWindow(starts, [0, 1_000_000], FIND_PAINT_BUDGET)).toHaveLength(
      FIND_PAINT_BUDGET
    );
    expect(matchesInWindow(starts, [0, 1_000_000], 0)).toEqual([]);
  });

  it("Should paint an ordinary line whole", () => {
    const few = starts.slice(0, FIND_DIRECT_PAINT_LIMIT);
    expect(matchesInWindow(few, [0, 1], FIND_PAINT_BUDGET)).toHaveLength(FIND_DIRECT_PAINT_LIMIT);
  });
});
