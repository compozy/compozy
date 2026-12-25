import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useId } from "react";
import {
  Button,
  ContextMenu,
  ContextMenuContent,
  ContextMenuTrigger,
  ListGroup,
  ListingRow,
  MenuTreeItems,
  Pill,
  Tooltip,
  TooltipTrigger,
  TooltipContent,
  VirtualList,
  cn,
  useVirtualList,
  type MenuTreeNode,
} from "@compozy/ui";
import { X } from "@compozy/ui/icons";
import { copyBrowserAddress, browserLocation } from "../lib/browser-address";
import {
  browserMarkText,
  browserTabCount,
  browserTabLayout,
  browserTabMark,
  type BrowserPageTab,
  type BrowserTabSection,
} from "../lib/browser-tab-groups";
import { BrowserSiteIcon } from "./browser-site-icon";
import { BrowserGroupLabel } from "./browser-tab-group";
import { BrowserTabMarkGlyph } from "./browser-tab-mark";

/** Longer lists render only the rows in view. */
const VIRTUAL_FROM = 30;

export interface StartTab extends BrowserPageTab {
  project?: string;
  /** The browser profile, when it is not the default one. */
  profile?: string;
  private?: boolean;
  /** The session that opened the page or that asks for the sign-in. */
  session?: string;
  /** The end of a pending sign-in request. */
  deadline?: string;
}
interface Actions {
  onOpenTab: (id: string) => void;
  onJournal: (tabId?: string, kind?: string) => void;
  onClose: (ids: string[]) => void;
}

/** The tabs of this Browser, in the groups of the strip. A close acts at once. `children` reports its result. */
export function BrowserStartTabs({
  tabs,
  children,
  ...actions
}: Actions & { tabs: StartTab[]; children?: React.ReactNode }) {
  const locale = useLocale();

  const { order, lists } = browserTabLayout(tabs, locale);
  const closable = order.filter(tab => tab.canClose);
  const idle = closable.filter(tab => tab.asleep);
  const close = (items: StartTab[]) => actions.onClose(items.map(tab => tab.id));
  return (
    <>
      {tabs.length > 1 && closable.length > 0 && (
        // The last label ends at the inset of the rows, not the plate that a hover shows.
        <div className="-mb-5 flex items-center gap-1 ps-4 pe-1.25">
          <h2 className="min-w-0 flex-1 truncate text-small-body font-medium text-fg">
            {m.browser_count_open_tabs({ count: tabs.length }, { locale })}
          </h2>
          {idle.length > 0 && (
            <Button size="sm" variant="ghost" onClick={() => close(idle)}>
              {m.browser_close_idle_tabs({}, { locale })}
            </Button>
          )}
          <Button size="sm" variant="ghost" onClick={() => close(closable)}>
            {m.browser_close_all({}, { locale })}
          </Button>
        </div>
      )}
      {children}
      {tabs.length > VIRTUAL_FROM ? (
        <VirtualSections {...actions} sections={lists} />
      ) : (
        lists.map(section => (
          <ListGroup
            key={section.key}
            role="group"
            aria-label={sectionName(section, locale)}
            label={<BrowserGroupLabel section={section} />}
            count={section.tabs.length}
          >
            {section.tabs.map(tab => (
              <TabRow key={tab.id} {...actions} tab={tab} />
            ))}
          </ListGroup>
        ))
      )}
    </>
  );
}

function sectionName(section: BrowserTabSection, locale: ReturnType<typeof useLocale>) {
  const name = section.label || m.browser_your_tabs({}, { locale });
  return name + ", " + browserTabCount(section.tabs.length, locale);
}

type Entry = StartTab | BrowserTabSection<StartTab>;
function isTab(entry: Entry | undefined): entry is StartTab {
  return entry !== undefined && "id" in entry;
}
function entryKey(entry: Entry) {
  return isTab(entry) ? entry.id : "group:" + entry.key;
}
/** A tab row is 52px. A group head is its line plus the space above it. */
function entrySize(entry: Entry) {
  return isTab(entry) ? 52 : 68;
}

function VirtualSections({
  sections,
  ...actions
}: Actions & { sections: BrowserTabSection<StartTab>[] }) {
  const items = sections.flatMap((section): Entry[] => [section, ...section.tabs]);
  const list = useVirtualList<Entry>({ items, getKey: entryKey, estimateSize: entrySize });
  return (
    <VirtualList
      list={list}
      className="max-h-120"
      renderItem={(entry, index) =>
        isTab(entry) ? (
          <TabRow {...actions} divided={isTab(items[index + 1])} tab={entry} />
        ) : (
          // Padding, not a margin: the list measures the box of each entry.
          <div className={cn(index > 0 && "pt-8")}>
            <ListGroup.Header
              label={<BrowserGroupLabel section={entry} />}
              count={entry.tabs.length}
            />
          </div>
        )
      }
    />
  );
}

interface TabRowProps extends Actions {
  tab: StartTab;
  /** Draws the hairline to the next tab in a list where each row is alone in its wrapper. */
  divided?: boolean;
}

function TabRow({ tab, divided = false, onOpenTab, onJournal, onClose }: TabRowProps) {
  const locale = useLocale();

  const detailId = useId();
  const mark = browserTabMark([tab]);
  const open = () => onOpenTab(tab.id);
  const close = () => onClose([tab.id]);
  const nodes: MenuTreeNode[] = [
    { kind: "item", id: "open", label: m.browser_open({}, { locale }), onSelect: open },
    {
      kind: "item",
      id: "copy",
      label: m.browser_copy_address({}, { locale }),
      disabled: !tab.url,
      onSelect: () => void copyBrowserAddress(tab.url),
    },
    {
      kind: "item",
      id: "external",
      label: m.browser_open_in_system_browser({}, { locale }),
      disabled: !browserLocation(tab.url).host,
      onSelect: () => window.open(tab.url, "_blank", "noopener,noreferrer"),
    },
  ];
  if (!tab.private)
    nodes.push({
      kind: "item",
      id: "journal",
      label: m.browser_show_in_journal({}, { locale }),
      onSelect: () => onJournal(tab.id),
    });
  if (tab.canClose)
    nodes.push(
      { kind: "separator", id: "divider" },
      {
        kind: "item",
        id: "close",
        label: m.browser_close_tab({}, { locale }),
        onSelect: close,
      }
    );
  return (
    <ContextMenu>
      <ContextMenuTrigger
        role="group"
        aria-label={tab.title}
        render={
          <ListingRow className={cn("group/tab relative h-13 py-1", divided && "last:border-b")} />
        }
      >
        <ListingRow.Icon>
          <span className={cn("grid", tab.asleep && "opacity-45 grayscale")}>
            <BrowserSiteIcon src={tab.icon} />
          </span>
        </ListingRow.Icon>
        <ListingRow.Main>
          <ListingRow.Name className="@max-md/listing-row:flex-nowrap">
            <ListingRow.Title>
              <Button
                size="sm"
                variant="ghost"
                className="h-auto max-w-full truncate p-0 after:absolute after:inset-0 hover:bg-transparent"
                aria-describedby={detailId}
                onClick={open}
              >
                <span className={cn("truncate", tab.asleep && "text-muted-foreground")}>
                  {tab.title}
                </span>
              </Button>
            </ListingRow.Title>
            {tab.project && <Pill size="xs">{tab.project}</Pill>}
            {tab.profile && <Pill size="xs">{tab.profile}</Pill>}
          </ListingRow.Name>
          <ListingRow.Description id={detailId}>
            {[browserLocation(tab.url).host, tab.asleep && m.browser_asleep({}, { locale })]
              .filter(Boolean)
              .join(" · ")}
          </ListingRow.Description>
        </ListingRow.Main>
        <ListingRow.Trail className="relative">
          {/* One child: a narrow row moves two or more to a second line, and this row has a fixed height.
              The mark and Close share one cell, so the mark stays at the edge until Close shows. A
              device without a hover shows both. */}
          <span className="grid items-center justify-items-end *:col-start-1 *:row-start-1 [@media(hover:none)]:flex [@media(hover:none)]:gap-2">
            {mark && (
              <span
                className={cn(
                  "inline-flex transition-opacity duration-fast",
                  tab.canClose &&
                    "group-focus-within/tab:opacity-0 group-hover/tab:opacity-0 [@media(hover:none)]:opacity-100!"
                )}
              >
                <BrowserTabMarkGlyph mark={mark} label={browserMarkText([tab], locale)} />
              </span>
            )}
            {tab.canClose && (
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      className="opacity-0 group-focus-within/tab:opacity-100 group-hover/tab:opacity-100 [@media(hover:none)]:opacity-100"
                      aria-label={m.browser_close_tab({}, { locale })}
                      onClick={close}
                    >
                      <X />
                    </Button>
                  }
                />
                <TooltipContent>{m.browser_close_tab({}, { locale })}</TooltipContent>
              </Tooltip>
            )}
          </span>
        </ListingRow.Trail>
      </ContextMenuTrigger>
      <ContextMenuContent>
        <MenuTreeItems host="context" nodes={nodes} />
      </ContextMenuContent>
    </ContextMenu>
  );
}
