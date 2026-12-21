import { useBrowserFindBar } from "../hooks/use-browser-find-bar";
import type { BrowserScope } from "../types";
import { BrowserFindView } from "./browser-find-view";

export function BrowserFindBar({
  scope,
  tabId,
  onClose,
}: {
  scope: BrowserScope;
  tabId: string;
  onClose: () => void;
}) {
  const find = useBrowserFindBar(scope, tabId);
  return <BrowserFindView {...find} onClose={onClose} />;
}
