import { isImeKey } from "@compozy/ui";
import { useEffect, useEffectEvent, useRef } from "react";
import type { BrowserAnnotationEditor } from "./use-browser-annotations";
import type { BrowserAnnotationTool } from "../lib/browser-annotations";

const shortcuts: Record<string, BrowserAnnotationTool> = {
  v: "select",
  r: "marquee",
  d: "draw",
  e: "erase",
};
export function useBrowserAnnotationKeys(editor: BrowserAnnotationEditor, idle: boolean) {
  const panel = useRef<HTMLElement>(null);
  const handle = useEffectEvent((event: KeyboardEvent) => {
    const target = event.target;
    if (
      isImeKey(event) ||
      event.defaultPrevented ||
      !idle ||
      editor.busy ||
      !(target instanceof HTMLElement)
    )
      return;
    if (event.key === "Escape") editor.cancel();
    else if (
      (event.metaKey || event.ctrlKey) &&
      event.key === "Enter" &&
      editor.canSend &&
      editor.canCommit
    )
      editor.submit(true);
    else {
      const tool = shortcuts[event.key.toLowerCase()];
      if (
        !tool ||
        event.metaKey ||
        event.altKey ||
        event.ctrlKey ||
        target.closest("input,textarea,select,[contenteditable]")
      )
        return;
      editor.setTool(tool);
    }
    event.preventDefault();
    event.stopPropagation();
  });
  useEffect(() => {
    const node = panel.current;
    if (!node) return;
    // The comment keeps the focus when the panel moves to or from the layer above the page.
    if (!node.contains(document.activeElement)) node.focus({ preventScroll: true });
    function key(event: KeyboardEvent) {
      handle(event);
    }
    node.addEventListener("keydown", key);
    return () => node.removeEventListener("keydown", key);
  }, []);
  return panel;
}
