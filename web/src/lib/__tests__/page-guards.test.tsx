// Suite: page guards
// Invariant: a part of the app that does not load reloads the page once for each newer build that
// the server has, and never over an open dialog or while the server does not answer. React goes on
// updating a page whose text the browser translated.
// Owning layer: web/src/lib. `main.tsx` installs both guards before React renders.
import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { ConfirmDialog } from "@compozy/ui";

import { installChunkReloadGuard } from "../chunk-reload-guard";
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
    render(
      <ConfirmDialog
        cancelLabel="Keep"
        confirmLabel="Discard"
        onConfirm={() => undefined}
        open
        title="Discard the draft?"
      />
    );

    reportFailedChunk();

    expect(fetchPage).not.toHaveBeenCalled();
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
