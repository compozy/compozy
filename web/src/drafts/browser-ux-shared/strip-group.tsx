/**
 * The pages of one agent: a label with the session name and its tabs, on one tray in the group's
 * color. The label has a small fixed width, because the page titles tell more than the name does;
 * the tooltip and All tabs give the full name. The label folds the group. A folded label keeps the
 * count and the loudest mark of the pages inside it.
 *
 * The group has no box: the label and the tabs are items of the strip's one flex row, so all tabs
 * of the strip share the free width equally. Each item draws its part of the tray.
 */
import type { CSSProperties } from "react";
import {
  ContextMenu,
  ContextMenuTrigger,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import type { Browser } from "./hooks/use-browser";
import { groupColor, isDivided, loudestMark, type Page, type PageGroup } from "./model";
import { GroupTray, StripTab, type StripTabProps } from "./strip-tab";
import { GroupMenuContent } from "./tab-menu";

const MARK_TEXT = { attention: "needs you", running: "in use" } as const;

export function GroupChip({
  group,
  pages,
  browser,
  readOnly,
  menuOpen,
  tabStop,
}: {
  group: PageGroup;
  pages: readonly Page[];
  browser: Browser;
  readOnly?: boolean;
  menuOpen?: boolean;
  tabStop: boolean;
}) {
  const mark = group.collapsed ? loudestMark(pages) : undefined;
  const count = `${pages.length} ${pages.length === 1 ? "tab" : "tabs"}`;
  return (
    <ContextMenu defaultOpen={menuOpen}>
      <ContextMenuTrigger render={<span className="relative flex" />}>
        <Tooltip>
          <TooltipTrigger
            delay={600}
            render={
              <button
                type="button"
                data-strip-item=""
                data-slot="browser-strip-group-chip"
                tabIndex={tabStop ? 0 : -1}
                aria-expanded={!group.collapsed}
                aria-label={[group.name, count, mark && MARK_TEXT[mark]].filter(Boolean).join(", ")}
                className={cn(
                  "flex h-7 items-center gap-1.5 rounded-sm px-2 text-meta font-medium whitespace-nowrap outline-none",
                  "text-[color-mix(in_oklab,var(--group)_80%,var(--color-fg))]",
                  "transition-[background-color] duration-fast hover:bg-[color-mix(in_oklab,var(--group)_16%,transparent)] focus-visible:shadow-focus-ring"
                )}
                onClick={() => browser.toggleGroup(group.id)}
              />
            }
          >
            <span className="max-w-22 truncate @max-[1400px]/strip:max-w-16">{group.name}</span>
            {group.collapsed ? (
              <span className="tabular-nums opacity-80">{pages.length}</span>
            ) : null}
            {mark ? <StateGlyph aria-hidden="true" size="sm" state={mark} /> : null}
          </TooltipTrigger>
          <TooltipContent side="bottom" className="block max-w-72 space-y-0.5">
            <p className="truncate font-medium">{group.name}</p>
            <p className="text-micro text-muted-foreground">
              {count} · {group.collapsed ? "Click to unfold" : "Click to fold"}
            </p>
          </TooltipContent>
        </Tooltip>
      </ContextMenuTrigger>
      <GroupMenuContent group={group} browser={browser} readOnly={readOnly} />
    </ContextMenu>
  );
}

export interface StripGroupProps {
  group: PageGroup;
  pages: readonly Page[];
  /** Nothing is before this group in the strip. */
  first: boolean;
  browser: Browser;
  readOnly?: boolean;
  menuOpen?: string;
  tabStopId: string;
  dragId: string | null;
  tabProps: Pick<StripTabProps, "onDrag" | "onDragOverPage">;
}

export function StripGroup({
  group,
  pages,
  first,
  browser,
  readOnly,
  menuOpen,
  tabStopId,
  dragId,
  tabProps,
}: StripGroupProps) {
  return (
    <div
      role="group"
      aria-label={`${group.name}, ${pages.length} ${pages.length === 1 ? "tab" : "tabs"}`}
      data-slot="browser-strip-group"
      className="contents"
      style={{ "--group": groupColor(group) } as CSSProperties}
    >
      <span
        className={cn(
          "relative flex h-full shrink-0 items-center pl-[3px]",
          group.collapsed && "pr-[3px]",
          !first && "ml-2"
        )}
      >
        <GroupTray start end={group.collapsed} />
        <GroupChip
          group={group}
          pages={pages}
          browser={browser}
          readOnly={readOnly}
          menuOpen={menuOpen === group.id}
          tabStop={tabStopId === group.id}
        />
      </span>
      {group.collapsed
        ? null
        : pages.map((page, index) => (
            <StripTab
              key={page.id}
              page={page}
              group={group}
              browser={browser}
              readOnly={readOnly}
              menuOpen={menuOpen === page.id}
              dragging={dragId === page.id}
              divided={isDivided(pages, index, browser.activeId)}
              last={index === pages.length - 1}
              tabStop={tabStopId === page.id}
              {...tabProps}
            />
          ))}
    </div>
  );
}
