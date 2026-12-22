import { ContextMenu, ContextMenuTrigger, Surface } from "@compozy/ui";
import { useEffect, useRef, type ReactNode } from "react";
import { BrowserPageMenuContent } from "../components/browser-page-menu";
import { BrowserGroupMenuContent, BrowserTabMenuContent } from "../components/browser-tab-menu";
import { fixedBrowserShortcuts } from "../lib/browser-shortcut-labels";
import {
  allGroupActions,
  allTabActions,
  desktopPageActions,
  menuTargets,
  streamedPageActions,
} from "./browser-menus";

const shortcuts = {
  ...fixedBrowserShortcuts,
  copy: "⌘C",
  paste: "⌘V",
  selectAll: "⌘A",
  reopen: "⌘⇧T",
};
const searchUrl = "https://duckduckgo.com/?q=%s";

const noop = () => {};

function menuFor(state: string): ReactNode {
  switch (state) {
    case "tab":
    case "agent-tab":
      return (
        <BrowserTabMenuContent
          tab={{
            pinned: false,
            sound: state === "tab" ? "playing" : undefined,
            group: { key: state === "tab" ? "operator" : "session:checkout" },
          }}
          can={allTabActions}
          hasOthers
          hasClosed
          shortcuts={shortcuts}
          onAction={noop}
        />
      );
    case "group":
      return <BrowserGroupMenuContent collapsed={false} can={allGroupActions} onAction={noop} />;
    default:
      return (
        <BrowserPageMenuContent
          target={menuTargets[state as keyof typeof menuTargets] ?? menuTargets.page}
          can={state === "streamed" ? streamedPageActions : desktopPageActions}
          history={{ back: true }}
          locked={state === "locked"}
          shortcuts={shortcuts}
          searchUrl={searchUrl}
          onAction={noop}
        />
      );
  }
}

/** Opens one menu of the Browser at a fixed point, as a right-click does. */
export function BrowserMenuPreview({ state }: { state: string }) {
  const trigger = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // The next task: the menu root must first attach its own listeners.
    const timer = window.setTimeout(() => {
      const element = trigger.current;
      if (!element) return;
      const { left, top } = element.getBoundingClientRect();
      element.dispatchEvent(
        new MouseEvent("contextmenu", {
          bubbles: true,
          cancelable: true,
          button: 2,
          clientX: left + 48,
          clientY: top + 32,
        })
      );
    });
    return () => window.clearTimeout(timer);
  }, []);
  return (
    <ContextMenu>
      <ContextMenuTrigger
        ref={trigger}
        render={<Surface variant="sunken" size="flush" className="h-96 w-full" />}
      />
      {menuFor(state)}
    </ContextMenu>
  );
}
