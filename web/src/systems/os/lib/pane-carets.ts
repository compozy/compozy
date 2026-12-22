interface Caret {
  anchor: Node;
  anchorOffset: number;
  focus: Node;
  focusOffset: number;
}

function holds(element: Element, node: Node, offset: number): boolean {
  const length = node instanceof CharacterData ? node.length : node.childNodes.length;
  return element.contains(node) && offset <= length;
}

/**
 * The last caret, or selected text, of each `contenteditable` element that had focus. A text field
 * keeps its own caret when it leaves the document. An editable element does not: the browser drops
 * the document selection with it, and `focus()` then puts the caret before the first character.
 */
export class PaneCarets {
  private readonly carets = new WeakMap<Element, Caret>();

  /** Reads the caret of the editable element that has focus now. */
  record(document: Document): void {
    const element = document.activeElement;
    if (element === null || !element.hasAttribute("contenteditable")) return;
    const selection = document.getSelection();
    const anchor = selection?.anchorNode;
    const focus = selection?.focusNode;
    if (!selection || !anchor || !focus) return;
    if (!element.contains(anchor) || !element.contains(focus)) return;
    const { anchorOffset, focusOffset } = selection;
    this.carets.set(element, { anchor, anchorOffset, focus, focusOffset });
  }

  /** Gives focus back to `element`, with the caret it had if that text is still there. */
  focus(element: HTMLElement): void {
    element.focus({ preventScroll: true });
    const caret = this.carets.get(element);
    if (caret === undefined || element.ownerDocument.activeElement !== element) return;
    const { anchor, anchorOffset, focus, focusOffset } = caret;
    if (!holds(element, anchor, anchorOffset) || !holds(element, focus, focusOffset)) return;
    element.ownerDocument
      .getSelection()
      ?.setBaseAndExtent(anchor, anchorOffset, focus, focusOffset);
  }
}
