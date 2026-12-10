import { HelpTip } from "@compozy/ui";
import { useRouter } from "@tanstack/react-router";
import type { MouseEvent, ReactNode } from "react";

import { isSameOriginPath } from "../../lib/panel-format";
import type { PanelBlock } from "../../types";

/**
 * The concept explanation beside a visualization block's title (`_uiux.md` S1, `HelpTip`): the
 * block's `subtitle`. Live status never goes into the tip.
 */
export function PanelVizHelp({ block }: { block: PanelBlock }) {
  if (!block.subtitle) return null;
  const title = block.title ?? "";
  return (
    <HelpTip label={title ? `About ${title.toLowerCase()}` : "About this view"}>
      {block.subtitle}
    </HelpTip>
  );
}

/**
 * Keeps a same-origin link inside the app: a click on an `<a href="/…">` that a component draws
 * goes through the router instead of reloading the page. External links keep their own target.
 */
export function PanelVizLinkScope({ children }: { children: ReactNode }) {
  // Outside a router (an isolated story or test) a link keeps its plain browser behavior.
  const router: ReturnType<typeof useRouter> | null = useRouter({ warn: false });
  const onClickCapture = (event: MouseEvent<HTMLElement>) => {
    if (!router || event.defaultPrevented || event.button !== 0) return;
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const anchor = (event.target as HTMLElement).closest("a[href]");
    const href = anchor?.getAttribute("href") ?? undefined;
    if (!anchor || anchor.getAttribute("target") === "_blank" || !isSameOriginPath(href)) return;
    event.preventDefault();
    router.history.push(href);
  };
  return (
    <div className="contents" onClickCapture={onClickCapture}>
      {children}
    </div>
  );
}
