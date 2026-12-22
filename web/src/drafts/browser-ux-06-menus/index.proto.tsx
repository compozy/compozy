import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Fragment, useEffect, useState } from "react";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuShortcut,
  ContextMenuTrigger,
} from "@compozy/ui";
import { BrowserScene } from "../browser-ux-shared/browser-scene";
import { useBrowser } from "../browser-ux-shared/hooks/use-browser";
import { BACKGROUND, GROUPS, PAGES } from "../browser-ux-shared/model";
import { BrowserPageContent } from "../browser-ux-shared/page-content";

export const meta = definePrototype({
  title: "Right-click menus",
  spec: "browser-ux",
  surface: "S9",
  route: "/browser/$tabId",
  roles: ["operator"],
  states: [
    { id: "page", label: "Page" },
    { id: "link", label: "Link" },
    { id: "image", label: "Image" },
    { id: "selection", label: "Selected text" },
    { id: "field", label: "Text field" },
    { id: "tab", label: "Tab" },
    { id: "group", label: "Agent group" },
  ],
});

type Target = "page" | "link" | "image" | "selection" | "field";
type Item = readonly [label: string, shortcut?: string, disabled?: boolean];

const MENUS: Record<Target, readonly (readonly Item[])[]> = {
  page: [
    [
      ["Back", "⌘["],
      ["Forward", "⌘]", true],
      ["Reload", "⌘R"],
    ],
    [
      ["Copy", "⌘C", true],
      ["Paste", "⌘V", true],
      ["Select all", "⌘A"],
    ],
    [["Inspect"]],
  ],
  link: [[["Open in new tab"], ["Copy link address"]], [["Inspect"]]],
  image: [[["Copy image"], ["Save image"]], [["Inspect"]]],
  selection: [[["Copy", "⌘C"], ["Search DuckDuckGo"], ["Add to conversation"]], [["Inspect"]]],
  field: [
    [
      ["Copy", "⌘C", true],
      ["Paste", "⌘V"],
      ["Select all", "⌘A"],
    ],
    [["Inspect"]],
  ],
};

/** The page and the element on it that each state opens its menu on. */
const SCENES: Record<string, { activeId: string; selector: string }> = {
  page: { activeId: "mine", selector: "[data-slot=browser-page]" },
  link: { activeId: "contrast", selector: "[data-slot=browser-page] a" },
  image: { activeId: "mine", selector: "[data-slot=browser-page] [role=img]" },
  selection: { activeId: "contrast", selector: "[data-slot=browser-page] h1 + p" },
  field: { activeId: "staging", selector: "[data-slot=browser-page] input" },
  tab: { activeId: "mine", selector: "[data-slot=browser-strip-group] [role=tab]" },
  group: { activeId: "mine", selector: "[data-slot=browser-strip-group-chip]" },
};

function targetOf(element: Element): Target {
  if (element.closest("a")) return "link";
  if (element.closest("[role=img], img, svg")) return "image";
  if (element.closest("input, textarea")) return "field";
  return window.getSelection()?.toString() ? "selection" : "page";
}

function openMenuOn(selector: string, state: string) {
  const element = document.querySelector(selector);
  if (!element) return;
  if (state === "selection") window.getSelection()?.selectAllChildren(element);
  const box = element.getBoundingClientRect();
  const inset = state === "page" ? 0.42 : 0.5;
  element.dispatchEvent(
    new MouseEvent("contextmenu", {
      bubbles: true,
      cancelable: true,
      button: 2,
      clientX: box.left + box.width * inset,
      clientY: box.top + box.height * 0.5,
    })
  );
}

function Menus({ state }: { state: string }) {
  const scene = SCENES[state] ?? SCENES.page!;
  const pages =
    state === "field"
      ? [...BACKGROUND.pages, { ...PAGES.staging, groupId: GROUPS.checkout.id }]
      : BACKGROUND.pages.map(page => ({ ...page, loading: false }));
  const browser = useBrowser({ ...BACKGROUND, pages, activeId: scene.activeId });
  const [target, setTarget] = useState<Target>("page");
  useEffect(() => {
    const timer = window.setTimeout(() => openMenuOn(scene.selector, state), 250);
    return () => window.clearTimeout(timer);
  }, [scene.selector, state]);

  function run(label: string) {
    if (label === "Open in new tab")
      browser.open({
        title: "Contrast (Enhanced) · WCAG 2.2",
        url: "https://www.w3.org/WAI/WCAG22/Understanding/contrast-enhanced",
        site: "w3c",
      });
  }

  return (
    <BrowserScene browser={browser}>
      {browser.active && browser.active.site !== "start" ? (
        <ContextMenu>
          <ContextMenuTrigger
            className="flex min-h-0 flex-1 flex-col select-text"
            onContextMenuCapture={event => setTarget(targetOf(event.target as Element))}
          >
            <BrowserPageContent page={browser.active} />
          </ContextMenuTrigger>
          <ContextMenuContent>
            {MENUS[target].map((group, index) => (
              <Fragment key={group[0]![0]}>
                {index > 0 ? <ContextMenuSeparator /> : null}
                {group.map(([label, shortcut, disabled]) => (
                  <ContextMenuItem key={label} disabled={disabled} onClick={() => run(label)}>
                    {label}
                    {shortcut ? <ContextMenuShortcut>{shortcut}</ContextMenuShortcut> : null}
                  </ContextMenuItem>
                ))}
              </Fragment>
            ))}
          </ContextMenuContent>
        </ContextMenu>
      ) : undefined}
    </BrowserScene>
  );
}

export default function Prototype({ state }: PrototypeProps) {
  return <Menus key={state} state={state} />;
}
