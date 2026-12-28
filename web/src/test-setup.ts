import * as matchers from "@testing-library/jest-dom/matchers";
import type { TestingLibraryMatchers } from "@testing-library/jest-dom/matchers";
import { beforeEach, expect, vi } from "vitest";

import { installCodeViewTestViewport } from "@compozy/ui/lib/code-view-test-viewport";

import { clearRetainedEditorDrafts } from "@/systems/agent/lib/retained-editor-drafts";

// Vitest evaluates a `?worker` module in the page. The highlight worker script would then add its
// `message` listener to the `window` of the test and answer each message that a suite dispatches.
// This module is the only importer of that script, and the session barrel loads it. An inert worker
// replaces it for every jsdom suite.
vi.mock("@compozy/ui/lib/code-highlight-worker", () => ({
  createCodeHighlightWorker: () =>
    ({
      postMessage: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      terminate: () => {},
    }) as unknown as Worker,
}));

// jest-dom 8 declares the pre-Vitest-5 assertion interface.
declare module "vitest" {
  interface Matchers<
    R extends void | Promise<void> = void | Promise<void>,
    T = unknown,
  > extends TestingLibraryMatchers<T, R> {}
}

expect.extend(matchers);

function createMemoryStorage(): Storage {
  const store = new Map<string, string>();

  return {
    get length() {
      return store.size;
    },
    clear() {
      store.clear();
    },
    getItem(key: string) {
      return store.get(key) ?? null;
    },
    key(index: number) {
      return Array.from(store.keys())[index] ?? null;
    },
    removeItem(key: string) {
      store.delete(key);
    },
    setItem(key: string, value: string) {
      store.set(key, value);
    },
  };
}

function storageIsUsable(storage: Storage | undefined): storage is Storage {
  if (!storage) return false;
  try {
    const probeKey = "__compozy_test_storage_probe__";
    storage.setItem(probeKey, "1");
    storage.removeItem(probeKey);
    return true;
  } catch {
    return false;
  }
}

function ensureWindowStorage(name: "localStorage" | "sessionStorage") {
  let storage: Storage | undefined;
  try {
    storage = window[name];
  } catch {
    storage = undefined;
  }
  if (storageIsUsable(storage)) return;

  Object.defineProperty(window, name, {
    configurable: true,
    value: createMemoryStorage(),
    writable: true,
  });
}

if (typeof window !== "undefined") {
  ensureWindowStorage("localStorage");
  ensureWindowStorage("sessionStorage");

  beforeEach(() => {
    window.localStorage.clear();
    window.sessionStorage.clear();
    // Agent editors keep unsaved drafts for the page's life (#1653); each case is a new page.
    clearRetainedEditorDrafts();
  });

  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => false,
    }),
  });

  class ResizeObserverMock {
    observe() {}
    unobserve() {}
    disconnect() {}
  }

  window.ResizeObserver = ResizeObserverMock;
  window.scrollTo = () => {};
  // The code and diff viewers render nothing while their scroll root has no layout.
  installCodeViewTestViewport();

  if (typeof Element !== "undefined" && !Element.prototype.getAnimations) {
    Element.prototype.getAnimations = function getAnimations() {
      return [];
    };
  }
  if (typeof Element !== "undefined" && !Element.prototype.checkVisibility) {
    Element.prototype.checkVisibility = function checkVisibility() {
      return this.isConnected;
    };
  }
  if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
    Element.prototype.scrollIntoView = function scrollIntoView() {};
  }
  if (typeof Element !== "undefined" && !Element.prototype.scrollTo) {
    Element.prototype.scrollTo = function scrollTo() {};
  }
  // jsdom has no layout for Ranges, so Lexical's scroll-into-view path — reached
  // whenever a focused editor commits a collapsed selection — throws without this.
  if (typeof Range !== "undefined" && typeof Range.prototype.getBoundingClientRect !== "function") {
    Range.prototype.getBoundingClientRect = function getBoundingClientRect() {
      return new DOMRect();
    };
  }
  // ProseMirror (the `@compozy/ui` Markdown editor) also measures selections
  // and hit-tests pointer downs; jsdom answers with empty boxes and no element.
  const emptyRects = () => Object.assign([], { item: () => null }) as unknown as DOMRectList;
  if (typeof Range !== "undefined" && typeof Range.prototype.getClientRects !== "function") {
    Range.prototype.getClientRects = emptyRects;
  }
  if (typeof Element !== "undefined" && typeof Element.prototype.getClientRects !== "function") {
    Element.prototype.getClientRects = emptyRects;
  }
  if (typeof document !== "undefined" && typeof document.elementFromPoint !== "function") {
    document.elementFromPoint = () => null;
  }
  // jsdom has no AnimationEvent. Without it, React listens for `webkitAnimationEnd` instead
  // of `animationend`, so `onAnimationEnd` never runs for a dispatched `animationend`. React
  // reads this once when react-dom loads, which happens after this setup file.
  if (typeof window.AnimationEvent === "undefined") {
    class AnimationEventPolyfill extends Event implements AnimationEvent {
      readonly animationName: string;
      readonly elapsedTime: number;
      readonly pseudoElement: string;

      constructor(type: string, init: AnimationEventInit = {}) {
        super(type, init);
        this.animationName = init.animationName ?? "";
        this.elapsedTime = init.elapsedTime ?? 0;
        this.pseudoElement = init.pseudoElement ?? "";
      }
    }
    window.AnimationEvent = AnimationEventPolyfill;
    globalThis.AnimationEvent = AnimationEventPolyfill;
  }
}
