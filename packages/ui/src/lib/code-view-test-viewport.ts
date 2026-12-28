// Test-only: jsdom suites install this fixture from their setup file. It is reached as
// `@compozy/ui/lib/code-view-test-viewport`, outside the root barrel, so no app code loads it.

/** The box that a Pierre `CodeView` root reports in jsdom when no test sets one. */
export const CODE_VIEW_TEST_VIEWPORT = { width: 800, height: 400 } as const;

/** `CodeView.setup` turns off scroll anchoring on its scroll root, and on no other element. */
function isCodeViewRoot(element: Element): boolean {
  return element instanceof HTMLElement && element.style.overflowAnchor === "none";
}

function clientSize(name: "clientWidth" | "clientHeight", side: "width" | "height"): void {
  const native = Object.getOwnPropertyDescriptor(Element.prototype, name);
  Object.defineProperty(Element.prototype, name, {
    configurable: true,
    get(this: Element) {
      if (isCodeViewRoot(this)) return this.getBoundingClientRect()[side];
      return (native?.get?.call(this) as number | undefined) ?? 0;
    },
  });
}

/**
 * Gives each Pierre `CodeView` a viewport in jsdom, which has no layout. Pierre renders nothing
 * while its scroll root reports an empty box, ignores scroll requests on it, and sizes its row
 * window from the root's client height. An empty root box becomes `CODE_VIEW_TEST_VIEWPORT`. A test
 * that stubs `getBoundingClientRect` sets the root box itself, and the client size follows that box.
 * Other elements keep jsdom's answers.
 */
export function installCodeViewTestViewport(): void {
  const nativeBox = Element.prototype.getBoundingClientRect;
  Element.prototype.getBoundingClientRect = function getBoundingClientRect(this: Element) {
    const box = nativeBox.call(this);
    if (box.width > 0 || box.height > 0 || !isCodeViewRoot(this)) return box;
    return new DOMRect(0, 0, CODE_VIEW_TEST_VIEWPORT.width, CODE_VIEW_TEST_VIEWPORT.height);
  };
  clientSize("clientWidth", "width");
  clientSize("clientHeight", "height");
}
