import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useId, useState } from "react";
import {
  Alert,
  AlertTitle,
  Button,
  ConfirmDialog,
  ContextMenu,
  ContextMenuContent,
  ContextMenuTrigger,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  ListGroup,
  ListingRow,
  MenuTreeItems,
  Pill,
  StatusDot,
  Tooltip,
  TooltipTrigger,
  TooltipContent,
  VirtualList,
  cn,
  useVirtualList,
  type MenuTreeNode,
  type StatusDotTone,
} from "@compozy/ui";
import { ChevronDown, ChevronRight, Ellipsis, X } from "@compozy/ui/icons";
import { copyBrowserAddress, browserLocation } from "../lib/browser-address";
import { BrowserSiteIcon } from "./browser-site-icon";

const groups = ["Needs you", "Agents driving", "Yours", "Idle", "Dormant"] as const;
export interface StartTab {
  project?: string;
  id: string;
  title: string;
  url: string;
  icon?: string;
  group: (typeof groups)[number];
  status: string;
  tone: StatusDotTone;
  profile?: string;
  canClose: boolean;
  protection?: "Monitored" | "Background";
  idle?: boolean;
  private?: boolean;
  session?: string;
  deadline?: string;
}
interface Actions {
  onOpenTab: (id: string) => void;
  onJournal: (tabId?: string, kind?: string) => void;
  onClose: (ids: string[]) => Promise<void>;
  closing?: boolean;
}

function closeWarning(tab: StartTab, locale: Locale = getLocale()) {
  if (tab.protection === "Monitored")
    return m.browser_closing_this_tab_can_interrupt_a_browser_monitor({}, { locale });
  if (tab.protection === "Background")
    return m.browser_closing_this_tab_can_interrupt_background_work({}, { locale });
  if (tab.group === "Agents driving" || tab.group === "Needs you")
    return m.browser_this_can_interrupt_an_agent_or_a_pending({}, { locale });
}

function closeDescription(tabs: StartTab[], locale: Locale = getLocale()) {
  const warnings = new Set<string>();
  for (const tab of tabs) {
    const warning = closeWarning(tab, locale);
    if (warning) warnings.add(warning);
  }
  return (
    [...warnings].join(" ") || m.browser_you_will_lose_unsaved_changes_in_these_tabs({}, { locale })
  );
}

export function BrowserStartTabs({
  tabs,
  limit,
  ...actions
}: Actions & { tabs: StartTab[]; limit?: boolean }) {
  const locale = useLocale();

  const [selection, setSelection] = useState<StartTab[]>([]);
  const closable = tabs.filter(t => t.canClose);
  const idle = closable.filter(t => t.group === "Idle" && t.idle !== false);
  const confirm = (items: StartTab[]) => {
    if (items.length === 1 && !closeWarning(items[0]!, locale))
      void actions.onClose(items.map(t => t.id));
    else setSelection(items);
  };
  const picked = closable.filter(item => selection.some(t => t.id === item.id));
  const closeIdle = idle.length > 0 && (
    <Button variant="ghost" size="sm" disabled={actions.closing} onClick={() => confirm(idle)}>
      {m.browser_close_idle_tabs({}, { locale })}
    </Button>
  );
  const render = (tab: StartTab) => (
    <TabRow key={tab.id} {...actions} tab={tab} close={() => confirm([tab])} />
  );
  return (
    <>
      {limit && (
        <Alert variant="warning">
          <AlertTitle>{m.browser_tab_limit_reached_close_a_tab_to_open({}, { locale })}</AlertTitle>
          {closeIdle}
        </Alert>
      )}
      <ListGroup
        label={m.browser_open_tabs({}, { locale })}
        count={tabs.length}
        actions={
          <>
            {closable.length > 1 && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => confirm(closable)}
                disabled={actions.closing}
              >
                {closable.length === tabs.length
                  ? m.browser_close_all({}, { locale })
                  : m.browser_close_available_tabs({}, { locale })}
              </Button>
            )}
          </>
        }
      >
        {tabs.length > 10 ? (
          <TabGroups tabs={tabs} render={render} idleAction={!limit && closeIdle} />
        ) : (
          tabs.map(render)
        )}
      </ListGroup>
      <ConfirmDialog
        tone="destructive"
        open={picked.length > 0}
        onOpenChange={open => {
          if (!open) setSelection([]);
        }}
        title={
          picked.length === 1
            ? m.browser_close_this_tab({}, { locale })
            : m.browser_close_count_tabs({ count: picked.length }, { locale })
        }
        description={closeDescription(picked, locale)}
        confirmLabel={
          picked.length === 1
            ? m.browser_close_tab({}, { locale })
            : m.browser_close_tabs({}, { locale })
        }
        cancelLabel={m.browser_cancel({}, { locale })}
        isPending={actions.closing}
        onConfirm={async () => {
          await actions.onClose(picked.map(t => t.id));
          setSelection([]);
        }}
      />
    </>
  );
}

type GroupHeading = { group: StartTab["group"]; count: number };
type GroupRow = StartTab | GroupHeading;
function rowKey(row: GroupRow) {
  return "id" in row ? row.id : "group:" + row.group;
}

function TabGroups({
  tabs,
  render,
  idleAction,
}: {
  tabs: StartTab[];
  render: (tab: StartTab) => React.ReactNode;
  idleAction: React.ReactNode;
}) {
  const locale = useLocale();

  const [collapsed, setCollapsed] = useState<ReadonlySet<StartTab["group"]>>(
    () => new Set(["Idle"])
  );
  const entries: GroupRow[] = [];
  for (const group of groups) {
    const members = tabs.filter(item => item.group === group);
    if (!members.length) continue;
    entries.push({ group, count: members.length });
    if (!collapsed.has(group)) entries.push(...members);
  }
  const list = useVirtualList<GroupRow>({ items: entries, getKey: rowKey, estimateSize: () => 52 });
  function row(entry: GroupRow) {
    if ("id" in entry) return render(entry);
    const { group, count } = entry;
    const folded = collapsed.has(group);
    return (
      <ListGroup.Header
        key={rowKey(entry)}
        className="h-[52px] flex-nowrap py-1"
        label={
          <Button
            variant="ghost"
            size="sm"
            aria-expanded={!folded}
            onClick={() => {
              const next = new Set(collapsed);
              if (!next.delete(group)) next.add(group);
              setCollapsed(next);
            }}
          >
            {folded ? <ChevronRight /> : <ChevronDown />}
            {
              {
                "Needs you": m.browser_needs_you({}, { locale }),
                "Agents driving": m.browser_agents_driving({}, { locale }),
                Yours: m.browser_yours({}, { locale }),
                Idle: m.browser_idle({}, { locale }),
                Dormant: m.browser_dormant({}, { locale }),
              }[group]
            }
          </Button>
        }
        count={count}
        actions={group === "Idle" && idleAction}
      />
    );
  }
  return tabs.length > 30 ? (
    <VirtualList list={list} className="max-h-96" renderItem={row} />
  ) : (
    <>{entries.map(row)}</>
  );
}

function TabRow({
  tab,
  close,
  onOpenTab,
  onJournal,
  closing,
}: Actions & { tab: StartTab; close: () => void }) {
  const locale = useLocale();

  const statusId = useId();
  const dormant = tab.group === "Dormant";
  const open = () => onOpenTab(tab.id);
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
        destructive: true,
        disabled: closing,
        onSelect: close,
      }
    );
  return (
    <ContextMenu>
      <ContextMenuTrigger
        role="group"
        aria-label={tab.title}
        render={<ListingRow className="group/tab relative h-[52px] py-1" />}
      >
        <ListingRow.Icon>
          <BrowserSiteIcon src={tab.icon} />
        </ListingRow.Icon>
        <ListingRow.Main>
          <ListingRow.Name className="@max-md/listing-row:flex-nowrap">
            <ListingRow.Title>
              <Button
                size="sm"
                variant="ghost"
                className="h-auto max-w-full truncate p-0 after:absolute after:inset-0 hover:bg-transparent"
                aria-describedby={statusId}
                onClick={open}
              >
                <span className={cn("truncate", dormant && "text-muted-foreground")}>
                  {tab.title}
                </span>
              </Button>
            </ListingRow.Title>
            {tab.project && <Pill size="xs">{tab.project}</Pill>}
            {tab.profile && <Pill size="xs">{tab.profile}</Pill>}
          </ListingRow.Name>
          <ListingRow.Description className="flex items-center gap-2 text-meta">
            <span className="truncate">{browserLocation(tab.url).path}</span>
            <StatusDot tone={tab.tone} size="sm" />
            <span id={statusId} className={dormant ? "shrink-0 text-muted-foreground" : "truncate"}>
              {tab.status}
            </span>
          </ListingRow.Description>
        </ListingRow.Main>
        <ListingRow.Trail className="relative flex gap-1 opacity-0 group-focus-within/tab:opacity-100 group-hover/tab:opacity-100 has-data-popup-open:opacity-100 [@media(hover:none)]:opacity-100">
          <span className="flex items-center gap-1">
            {tab.canClose && (
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      aria-label={m.browser_close_tab({}, { locale })}
                      disabled={closing}
                      onClick={close}
                    >
                      <X />
                    </Button>
                  }
                />
                <TooltipContent>{m.browser_close_tab({}, { locale })}</TooltipContent>
              </Tooltip>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={m.browser_tab_actions({}, { locale })}
                  >
                    <Ellipsis />
                  </Button>
                }
              />
              <DropdownMenuContent>
                <MenuTreeItems host="dropdown" nodes={nodes} />
              </DropdownMenuContent>
            </DropdownMenu>
          </span>
        </ListingRow.Trail>
      </ContextMenuTrigger>
      <ContextMenuContent>
        <MenuTreeItems host="context" nodes={nodes} />
      </ContextMenuContent>
    </ContextMenu>
  );
}
