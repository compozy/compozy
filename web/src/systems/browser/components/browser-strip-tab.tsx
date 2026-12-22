import type { ReactNode } from "react";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  ContextMenu,
  ContextMenuTrigger,
  Spinner,
  TabStripAction,
  TabStripTab,
  cn,
} from "@compozy/ui";
import { Pin, Volume2, VolumeOff } from "@compozy/ui/icons";
import { browserLocation } from "../lib/browser-address";
import {
  browserMarkText,
  browserTabMark,
  browserTabSummary,
  type BrowserPageTab,
} from "../lib/browser-tab-groups";
import { BrowserSiteIcon } from "./browser-site-icon";
import { BrowserTabMarkGlyph } from "./browser-tab-mark";

function SoundControl({ sound, onToggle }: { sound: "playing" | "muted"; onToggle?: () => void }) {
  const locale = useLocale();

  const Icon = sound === "muted" ? VolumeOff : Volume2;
  if (!onToggle)
    return (
      <span className="grid size-5 shrink-0 place-items-center text-fg-2">
        <Icon aria-hidden="true" className="size-3.25" />
      </span>
    );
  return (
    <TabStripAction
      aria-label={
        sound === "muted"
          ? m.browser_unmute_tab({}, { locale })
          : m.browser_mute_tab({}, { locale })
      }
      onClick={onToggle}
    >
      <Icon aria-hidden="true" className="size-3.25" />
    </TabStripAction>
  );
}

export interface BrowserStripTabProps {
  tab: BrowserPageTab;
  /** The name of the group that holds the tab. The operator's own tabs have none. */
  group?: string;
  active: boolean;
  dragging?: boolean;
  readOnly?: boolean;
  /** `ContextMenuContent` for this tab. */
  menu?: ReactNode;
  onSelect: (id: string) => void;
  onClose: (ids: string[]) => void;
  onMute: (id: string, muted: boolean) => void;
}

/**
 * One page in the Browser's tab strip: the site icon and the page title, with no surface until it
 * is the active tab. A pinned tab is its icon, with the mark on the corner.
 */
export function BrowserStripTab({
  tab,
  group,
  active,
  dragging,
  readOnly,
  menu,
  onSelect,
  onClose,
  onMute,
}: BrowserStripTabProps) {
  const locale = useLocale();

  const mark = browserTabMark([tab]);
  const detail = [
    browserLocation(tab.url).host,
    group,
    mark && browserMarkText(mark, locale),
    tab.asleep && m.browser_asleep({}, { locale }),
  ].filter(Boolean);
  const view = (
    <TabStripTab
      data-tab-id={tab.id}
      value={tab.id}
      title={tab.title}
      label={browserTabSummary(tab, group, locale)}
      active={active}
      pinned={tab.pinned}
      tone={tab.unseen ? "strong" : tab.asleep ? "quiet" : "default"}
      dragging={dragging}
      icon={
        tab.loading ? (
          <Spinner aria-hidden="true" className="size-3.5" />
        ) : (
          <span className={cn("grid", tab.asleep && "opacity-45 grayscale")}>
            <BrowserSiteIcon src={tab.icon} />
          </span>
        )
      }
      mark={mark && <BrowserTabMarkGlyph mark={mark} />}
      actions={
        tab.sound && (
          <SoundControl
            sound={tab.sound}
            onToggle={readOnly ? undefined : () => onMute(tab.id, tab.sound !== "muted")}
          />
        )
      }
      tooltip={
        <>
          <p className="flex items-baseline gap-1.5 font-medium">
            {tab.pinned ? <Pin aria-hidden="true" className="size-3 shrink-0" /> : null}
            <span className="min-w-0 wrap-anywhere">{tab.title}</span>
          </p>
          {detail.length > 0 ? (
            <p className="wrap-anywhere text-micro text-muted-foreground">{detail.join(" · ")}</p>
          ) : null}
        </>
      }
      onSelect={() => onSelect(tab.id)}
      onClose={!readOnly && tab.canClose ? () => onClose([tab.id]) : undefined}
      closeLabel={m.browser_close_tab({}, { locale })}
    />
  );
  if (!menu) return view;
  return (
    <ContextMenu>
      <ContextMenuTrigger render={view} />
      {menu}
    </ContextMenu>
  );
}
