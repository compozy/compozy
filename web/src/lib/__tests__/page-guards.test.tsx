// Suite: page guards
// Invariant: a part of the app that does not load reloads the page once for each newer build that
// the server has, and never over an open dialog or while the server does not answer. React goes on
// updating a page whose text the browser translated. A dropped file never replaces the page.
// Owning layer: web/src/lib. `main.tsx` installs the guards before React renders.
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { createDeferred } from "@/test/event-recorder";
import { ConfirmDialog } from "@compozy/ui";

import { installChunkReloadGuard } from "../chunk-reload-guard";
import { installFileDropGuard } from "../file-drop-guard";
import { installPageTranslationGuard } from "../page-translation-guard";

const LOADED_ENTRY = "/assets/index-loaded.js";

describe("installChunkReloadGuard", () => {
  const originalLocation = window.location;
  const reload = vi.fn();
  const fetchPage = vi.fn<() => Promise<Response>>();
  let entry: HTMLScriptElement;
  let dispose: () => void;

  const serve = (entrySrc: string) =>
    fetchPage.mockImplementation(async () => {
      const script = `<script type="module" crossorigin src="${entrySrc}"></script>`;
      return new Response(`<!doctype html><html><head>${script}</head><body></body></html>`);
    });
  const openDialog = () =>
    render(
      <ConfirmDialog
        cancelLabel="Keep"
        confirmLabel="Discard"
        onConfirm={() => undefined}
        open
        title="Discard the draft?"
      />
    );
  const reportFailedChunk = () => window.dispatchEvent(new Event("vite:preloadError"));
  /** The guard takes a report only after it settled the one before. */
  const failChunk = async () => {
    const checks = fetchPage.mock.calls.length;
    await vi.waitFor(() => {
      reportFailedChunk();
      expect(fetchPage).toHaveBeenCalledTimes(checks + 1);
    });
  };

  beforeEach(() => {
    sessionStorage.clear();
    reload.mockReset();
    fetchPage.mockReset();
    vi.stubGlobal("fetch", fetchPage);
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { ...originalLocation, reload },
    });
    entry = document.createElement("script");
    entry.type = "module";
    entry.setAttribute("src", LOADED_ENTRY);
    document.head.append(entry);
    dispose = installChunkReloadGuard();
  });

  afterEach(() => {
    dispose();
    entry.remove();
    Object.defineProperty(window, "location", { configurable: true, value: originalLocation });
    vi.unstubAllGlobals();
  });

  it("Should reload once for each newer build", async () => {
    serve("/assets/index-newer.js");
    await failChunk();
    await failChunk();
    await failChunk();
    expect(reload).toHaveBeenCalledOnce();

    serve("/assets/index-newest.js");
    await failChunk();
    await failChunk();
    expect(reload).toHaveBeenCalledTimes(2);
  });

  it.each([
    ["serves the loaded build", () => serve(LOADED_ENTRY)],
    ["does not answer", () => fetchPage.mockRejectedValue(new TypeError("Failed to fetch"))],
    [
      "answers with an error",
      () => fetchPage.mockImplementation(async () => new Response("", { status: 503 })),
    ],
  ])("Should keep the page when the server %s", async (_state, answer) => {
    answer();
    await failChunk();
    await failChunk();

    expect(reload).not.toHaveBeenCalled();
  });

  it("Should keep the page while a dialog is open", () => {
    serve("/assets/index-newer.js");
    openDialog();

    reportFailedChunk();

    expect(fetchPage).not.toHaveBeenCalled();
  });

  it("Should keep the page when a dialog opens while the server answers", async () => {
    serve("/assets/index-newer.js");

    reportFailedChunk();
    openDialog();
    // The guard looks for a dialog again when it has the answer, and decides at once.
    const lookedAgain = createDeferred<void>();
    const query = document.querySelector.bind(document);
    const lookup = vi.spyOn(document, "querySelector").mockImplementation((selector: string) => {
      if (selector.includes('role="dialog"')) lookedAgain.resolve();
      return query(selector);
    });
    onTestFinished(() => lookup.mockRestore());
    await lookedAgain.promise;

    expect(reload).not.toHaveBeenCalled();
  });
});

describe("installPageTranslationGuard", () => {
  beforeEach(() => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const dispose = installPageTranslationGuard();
    onTestFinished(() => {
      dispose();
      warn.mockRestore();
    });
  });

  function Turn({ working, heading = false }: { working: boolean; heading?: boolean }) {
    return (
      <p data-testid="turn">
        {heading ? <b>Turn 2</b> : null}
        {working ? "Working" : null}
        <button type="button">Stop</button>
      </p>
    );
  }

  /** The translator puts its own element in the place of a text, with the text in it or without. */
  function translate(text: string, keepsText: boolean) {
    const node = [...screen.getByTestId("turn").childNodes].find(
      child => child.textContent === text
    );
    if (!node) throw new Error(`The page has no text ${text}.`);
    const translated = document.createElement("font");
    node.replaceWith(translated);
    translated.append(keepsText ? node : "Trabalhando");
  }

  it.each([true, false])(
    "Should remove a translated text (text moved: %s)",
    (keepsText: boolean) => {
      const view = render(<Turn working />);
      translate("Working", keepsText);

      view.rerender(<Turn working={false} />);

      expect(screen.queryByText("Working")).not.toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Stop" })).toBeInTheDocument();
    }
  );

  it.each([true, false])(
    "Should insert before a translated text (text moved: %s)",
    (keepsText: boolean) => {
      const view = render(<Turn working />);
      translate("Working", keepsText);

      view.rerender(<Turn heading working />);

      expect(screen.getByText("Turn 2")).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Stop" })).toBeInTheDocument();
    }
  );
});

describe("installFileDropGuard", () => {
  beforeEach(() => {
    onTestFinished(installFileDropGuard());
  });

  /** What the browser does next: `open` is its default, which leaves the page. */
  function drag(target: HTMLElement, types: string[]) {
    const dataTransfer = { dropEffect: "copy", types };
    const events = [fireEvent.dragOver, fireEvent.drop];
    const outcomes = events.map(fire => (fire(target, { dataTransfer }) ? "open" : "stay"));
    return { dropEffect: dataTransfer.dropEffect, outcomes };
  }

  it("Should keep the page when a file misses every drop target", () => {
    render(<p>Desk</p>);

    expect(drag(screen.getByText("Desk"), ["Files"])).toEqual({
      dropEffect: "none",
      outcomes: ["stay", "stay"],
    });
  });

  it("Should leave a target that takes the file alone", () => {
    render(
      <div onDragOver={event => event.preventDefault()} onDrop={event => event.preventDefault()}>
        Drop here
      </div>
    );

    expect(drag(screen.getByText("Drop here"), ["Files"])).toEqual({
      dropEffect: "copy",
      outcomes: ["stay", "stay"],
    });
  });

  it("Should leave a file input and a drag without files to the browser", () => {
    render(
      <>
        <input aria-label="Choose a file" type="file" />
        <p>Desk</p>
      </>
    );

    const untouched = { dropEffect: "copy", outcomes: ["open", "open"] };
    expect(drag(screen.getByLabelText("Choose a file"), ["Files"])).toEqual(untouched);
    expect(drag(screen.getByText("Desk"), ["text/plain"])).toEqual(untouched);
  });
});
