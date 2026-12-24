import { useLayoutEffect } from "react";
import { useBrowserFindBar } from "../hooks/use-browser-find-bar";
import type { BrowserHighlight, BrowserScope } from "../types";
import { BrowserFindView } from "./browser-find-view";

export function BrowserFindBar({
  scope,
  tabId,
  documentKey,
  onClose,
  onHighlight,
}: {
  scope: BrowserScope;
  tabId: string;
  /** Changes with each new document. A result applies only to the document that Find searched. */
  documentKey: number;
  onClose: () => void;
  onHighlight?: (mark?: BrowserHighlight) => void;
}) {
  const { highlight, ...find } = useBrowserFindBar(scope, tabId, documentKey);
  useLayoutEffect(() => {
    onHighlight?.(highlight ?? undefined);
    return () => onHighlight?.(undefined);
  }, [highlight, onHighlight]);
  return <BrowserFindView {...find} onClose={onClose} />;
}
