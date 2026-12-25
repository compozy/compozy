/**
 * The keyboard is in this document, or in the guest page that a desktop window embeds in it.
 *
 * An embedded guest stays the active element after the operator goes to another application, so
 * this answer can stay true too long. Do not use it to decide that the operator saw something.
 */
export function documentInUse(): boolean {
  return document.hasFocus() || document.activeElement?.localName === "webview";
}
