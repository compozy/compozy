import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { HelpTip, type RunTransitLinkSlotProps } from "@compozy/ui";
import { useRouter } from "@tanstack/react-router";
import type { MouseEvent } from "react";

import type { PanelBlock } from "../../types";

/**
 * The concept explanation beside a visualization block's title (`_uiux.md` S1, `HelpTip`): the
 * block's `subtitle`. Live status never goes into the tip.
 */
export function PanelVizHelp({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  if (!block.subtitle) return null;
  const title = block.title ?? "";
  return (
    <HelpTip
      label={
        title
          ? m.panels_about_value({ value: title.toLowerCase() }, { locale })
          : m.panels_about_this_view({}, { locale })
      }
    >
      {block.subtitle}
    </HelpTip>
  );
}

/**
 * A visualization link (`panelVizLink`). An external target opens in a new tab. A same-origin
 * path navigates through the router and keeps the page. A modified click keeps the browser
 * behavior, and outside a router (an isolated story or test) the link is a plain anchor.
 */
export function PanelVizLink({ link, className, children }: RunTransitLinkSlotProps) {
  const router: ReturnType<typeof useRouter> | null = useRouter({ warn: false });
  if (link.external) {
    return (
      <a className={className} href={link.href} rel="noreferrer" target="_blank">
        {children}
      </a>
    );
  }
  const onClick = (event: MouseEvent<HTMLAnchorElement>) => {
    if (!router || event.defaultPrevented || event.button !== 0) return;
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    router.history.push(link.href);
  };
  return (
    <a className={className} href={link.href} onClick={onClick}>
      {children}
    </a>
  );
}
