"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { ChevronLeft, MoreHorizontal } from "../../icons";
import { Popover, PopoverContent, PopoverTrigger } from "../popover";
import { KindIcon } from "./kind-icon";

import { cn } from "../../lib/utils";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "../dropdown-menu";
import {
  createTopbarSlotStore,
  TopbarSlotContext,
  TopbarSlotSettersContext,
  type TopbarCrumb,
  type TopbarSlotStore,
  type TopbarSlotValue,
  useTopbarSlotValue,
} from "./hooks/use-topbar-slot";

interface TopbarSlotProviderProps {
  children: React.ReactNode;
  /** External store handle so a shell can read this surface's slot (deck labels). */
  store?: TopbarSlotStore;
}

function TopbarSlotProvider({ children, store }: TopbarSlotProviderProps) {
  const [fallback] = React.useState(createTopbarSlotStore);
  const active = store ?? fallback;
  return (
    <TopbarSlotSettersContext.Provider value={active}>
      <TopbarSlotContext.Provider value={active}>{children}</TopbarSlotContext.Provider>
    </TopbarSlotSettersContext.Provider>
  );
}

interface TopbarProps extends Omit<React.ComponentProps<"header">, "title"> {
  /**
   * Window controls anchored at the end edge, after the published trail and a
   * hairline divider (identity · trail · controls).
   */
  controls?: React.ReactNode;
  /** Current route / leaf identity rendered as the shell-level H1. */
  title: React.ReactNode;
  /** Ref used by the shell to transfer focus after path navigation. */
  titleRef?: React.Ref<HTMLHeadingElement>;
  /** Root identity glyph (rendered in the identity well) when the publisher has not supplied `slot.glyph`. */
  glyph?: React.ReactNode;
  /**
   * Host context shown before the identity (e.g. which project a window belongs
   * to). It never truncates the title away: it shrinks first.
   */
  leading?: React.ReactNode;
}

const MAX_VISIBLE_PARENT_CRUMBS = 2;

function collapseCrumbs(crumbs: readonly TopbarCrumb[]): {
  visible: readonly TopbarCrumb[];
  hidden: readonly TopbarCrumb[];
} {
  if (crumbs.length <= MAX_VISIBLE_PARENT_CRUMBS) {
    return { visible: crumbs, hidden: [] };
  }
  return {
    visible: [crumbs[0]!, crumbs[crumbs.length - 1]!],
    hidden: crumbs.slice(1, -1),
  };
}

const CRUMB_SEPARATOR_CLASS = "px-0.5 text-small-body text-faint";

/** The document's own ⋯ menu, right after the title (prototype `.id .more`). */
function TopbarIdentityOverflow({
  overflow,
  drillIn,
}: {
  overflow: React.ReactNode;
  drillIn: boolean;
}) {
  if (!overflow) return null;
  return (
    <div
      data-slot="topbar-overflow"
      data-testid="topbar-overflow"
      // Drill-in identity packs back/crumbs at gap-1; keep the 9px identity gap before ⋯.
      className={cn("inline-flex shrink-0 items-center", drillIn && "pl-1.25")}
    >
      {overflow}
    </div>
  );
}

function TopbarIdentityCount({ count, drillIn }: { count: React.ReactNode; drillIn: boolean }) {
  if (count === undefined || count === null) return null;
  return (
    <span
      data-slot="topbar-count"
      // The same 9px identity gap as at the root, where the row itself is spaced at 9px.
      className={cn(
        "shrink-0 font-mono text-mono-id tabular-nums text-faint",
        drillIn && "pl-1.25"
      )}
    >
      {count}
    </span>
  );
}

/** Collapsed middle crumbs behind a `…` menu, after the first visible crumb. */
function TopbarHiddenCrumbs({ hidden }: { hidden: readonly TopbarCrumb[] }) {
  const locale = useLocale();
  return (
    <>
      <span aria-hidden="true" className={CRUMB_SEPARATOR_CLASS}>
        /
      </span>
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={m.ui_controls_show_hidden_path_levels({}, { locale })}
          data-slot="topbar-crumb-more"
          render={
            <button
              type="button"
              className="rounded-sm px-1 py-px text-ws-name font-medium text-faint hover:bg-surface-2 hover:text-fg focus-visible:outline-none focus-visible:shadow-focus-ring"
            />
          }
        >
          <span aria-hidden="true">…</span>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-auto">
          {hidden.map(hiddenCrumb => (
            <DropdownMenuItem key={hiddenCrumb.id} onClick={hiddenCrumb.onSelect}>
              {hiddenCrumb.label}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  );
}

function TopbarCrumbTrail({
  parents,
  hasBack,
  leaf,
  titleRef,
}: {
  parents: readonly TopbarCrumb[];
  /** The Back button leads to the parent, so a narrow head shows only the page name. */
  hasBack: boolean;
  leaf: React.ReactNode;
  titleRef?: React.Ref<HTMLHeadingElement>;
}) {
  const locale = useLocale();
  const { visible, hidden } = collapseCrumbs(parents);
  return (
    <nav
      data-slot="topbar-crumbs"
      aria-label={m.ui_controls_window_path({}, { locale })}
      // Parent crumbs yield before the leaf title; the nav clips what cannot fit.
      className="flex min-w-0 items-center gap-0.5 overflow-hidden"
    >
      {visible.length > 0 ? (
        <div
          data-slot="topbar-parents"
          // `contents` keeps the crumbs in the row of the nav, so each one can shrink.
          className={cn("contents", hasBack && "@max-md/topbar:hidden")}
        >
          {visible.map((crumb, index) => (
            <React.Fragment key={crumb.id}>
              {index > 0 ? (
                <span aria-hidden="true" className={CRUMB_SEPARATOR_CLASS}>
                  /
                </span>
              ) : null}
              <button
                type="button"
                data-slot="topbar-crumb"
                onClick={crumb.onSelect}
                // A smaller factor takes a fraction of a pixel from the leaf, which cuts its name.
                className="max-w-[150px] shrink-[10000] truncate rounded-sm px-1 py-px text-ws-name font-medium text-subtle hover:bg-surface-2 hover:text-fg focus-visible:outline-none focus-visible:shadow-focus-ring"
              >
                {crumb.label}
              </button>
              {index === 0 && hidden.length > 0 ? <TopbarHiddenCrumbs hidden={hidden} /> : null}
            </React.Fragment>
          ))}
          <span aria-hidden="true" className={CRUMB_SEPARATOR_CLASS}>
            /
          </span>
        </div>
      ) : null}
      <TopbarTitle titleRef={titleRef} className="pl-1">
        {leaf}
      </TopbarTitle>
    </nav>
  );
}

function TopbarIdentityGlyph({
  mark,
  presentation,
}: {
  mark: React.ReactNode;
  presentation: TopbarSlotValue["glyphPresentation"];
}) {
  if (!mark) return null;
  if (presentation === "state") {
    return (
      <span
        data-slot="topbar-glyph"
        data-presentation="state"
        aria-hidden="true"
        className="inline-flex shrink-0 items-center justify-center text-brand"
      >
        {mark}
      </span>
    );
  }
  return (
    <KindIcon
      aria-hidden="true"
      data-slot="topbar-glyph"
      data-presentation="icon"
      glyph={mark}
      size="sm"
      tone="well"
    />
  );
}

/** Keeps identity controls visible while long titles disclose their complete text. */
function TopbarIdentity({
  title,
  titleRef,
  glyph,
  slot,
}: {
  title: React.ReactNode;
  titleRef?: React.Ref<HTMLHeadingElement>;
  glyph?: React.ReactNode;
  slot: TopbarSlotValue | null;
}) {
  const locale = useLocale();
  const leaf = slot?.crumb ?? title;
  const parents = slot?.crumbs ?? [];
  const onBack = slot?.onBack;
  const drillIn = Boolean(onBack) || parents.length > 0;

  // The ⋯ menu belongs to the identity; status chips and actions stay in the trail.
  const overflow = <TopbarIdentityOverflow drillIn={drillIn} overflow={slot?.overflow} />;
  const count = <TopbarIdentityCount count={slot?.count} drillIn={drillIn} />;

  if (drillIn) {
    return (
      <div data-slot="topbar-identity" className="flex min-w-0 items-center gap-1">
        {onBack ? (
          <button
            type="button"
            data-slot="topbar-back"
            aria-label={m.ui_controls_back_one_level({}, { locale })}
            onClick={onBack}
            className="inline-flex size-6.5 shrink-0 items-center justify-center rounded-xs text-subtle transition-colors duration-fast hover:bg-surface-2 hover:text-fg focus-visible:outline-none focus-visible:shadow-focus-ring"
          >
            <ChevronLeft aria-hidden="true" className="size-4" />
          </button>
        ) : null}
        <TopbarCrumbTrail
          hasBack={Boolean(onBack)}
          leaf={leaf}
          parents={parents}
          titleRef={titleRef}
        />
        {count}
        {overflow}
      </div>
    );
  }

  return (
    <div data-slot="topbar-identity" className="flex min-w-0 items-center gap-2.25">
      <TopbarIdentityGlyph mark={slot?.glyph ?? glyph} presentation={slot?.glyphPresentation} />
      <TopbarTitle titleRef={titleRef}>{leaf}</TopbarTitle>
      {count}
      {overflow}
    </div>
  );
}

/** Constrains the heading and exposes the full title to keyboard and pointer users. */
function TopbarTitle({
  children,
  titleRef,
  className,
}: {
  children: React.ReactNode;
  titleRef?: React.Ref<HTMLHeadingElement>;
  className?: string;
}) {
  const locale = useLocale();
  const titleId = React.useId();
  return (
    <>
      <span id={`${titleId}-action`} hidden>
        {m.ui_controls_show_full_title({}, { locale })}
      </span>
      <h1
        ref={titleRef}
        aria-labelledby={titleId}
        tabIndex={-1}
        data-slot="topbar-title"
        data-testid="topbar-title-text"
        className={cn("min-w-0 max-w-xs text-heading font-medium text-fg outline-none", className)}
      >
        <Popover>
          <PopoverTrigger
            aria-labelledby={`${titleId}-action ${titleId}`}
            className="block max-w-full truncate rounded-sm text-left focus-visible:outline-none focus-visible:shadow-focus-ring"
          >
            <span id={titleId}>{children}</span>
          </PopoverTrigger>
          <PopoverContent
            align="start"
            aria-label={m.ui_controls_full_title({}, { locale })}
            className="max-h-64 max-w-[calc(100vw-2rem)] overflow-auto whitespace-pre-wrap select-text [overflow-wrap:anywhere]"
          >
            {children}
          </PopoverContent>
        </Popover>
      </h1>
    </>
  );
}

/** Status meta, then the published actions, at the end of the head. */
function TopbarTrail({ slot }: { slot: TopbarSlotValue | null }) {
  if (!slot?.status && !slot?.actions) return null;
  return (
    // Width goes to the identity and the actions first; the status meta only
    // gets what is left. Its inline-size containment keeps it out of the
    // trail's intrinsic width, so the title never truncates while status
    // items still fit, and the status sheds or clips its own items instead.
    <div
      data-slot="topbar-trailing"
      className={cn(
        "flex items-center justify-end gap-2",
        slot.status ? "flex-1" : "min-w-0 shrink-0"
      )}
    >
      {slot.status ? (
        <div
          data-slot="topbar-status"
          className="flex min-w-0 flex-1 items-center justify-end gap-1.5 overflow-hidden [contain:inline-size]"
        >
          {slot.status}
        </div>
      ) : null}
      {slot.status && slot.actions && slot.actionsDivider !== false ? (
        <span
          aria-hidden="true"
          data-slot="topbar-vsep"
          // A narrow head has no room for the status, so the hairline would divide nothing.
          className="h-3.5 w-px shrink-0 bg-line-strong @max-md/topbar:hidden"
        />
      ) : null}
      {slot.actions ? (
        <div data-slot="topbar-actions" className="flex shrink-0 items-center gap-1.5">
          {slot.actions}
        </div>
      ) : null}
    </div>
  );
}

function Topbar({ controls, title, titleRef, glyph, leading, className, ...props }: TopbarProps) {
  const slot = useTopbarSlotValue();
  const hasControls = controls != null;
  const lead = slot?.leading ?? leading;

  return (
    <header
      data-slot="topbar"
      className={cn(
        "@container/topbar flex h-window-head min-w-0 shrink-0 items-center gap-2.5 overflow-hidden border-b border-line bg-canvas pr-2 pl-4",
        className
      )}
      {...props}
    >
      {slot?.start != null ? (
        <div data-slot="topbar-start" className="flex shrink-0 items-center">
          {slot.start}
        </div>
      ) : null}
      {lead != null ? (
        <div data-slot="topbar-leading" className="flex min-w-0 shrink-[2] items-center">
          {lead}
        </div>
      ) : null}
      <TopbarIdentity title={title} titleRef={titleRef} glyph={glyph} slot={slot} />
      {slot?.context != null ? (
        <div
          data-slot="topbar-context"
          // The identity keeps its name; the pickers yield all the width they can first. A smaller
          // factor takes a fraction of a pixel from a short title, which is enough to cut it.
          className="flex min-w-0 shrink-[10000] items-center"
        >
          {slot.context}
        </div>
      ) : null}
      <div
        data-slot="topbar-flex"
        className={cn("min-h-full min-w-2 self-stretch", slot?.status ? "flex-none" : "flex-1")}
      />
      <TopbarTrail slot={slot} />
      {hasControls ? (
        <>
          <span
            aria-hidden="true"
            data-slot="topbar-controls-vsep"
            className="mx-1.5 h-4.5 w-px shrink-0 bg-line"
          />
          <div data-slot="topbar-controls" className="flex shrink-0 items-center">
            {controls}
          </div>
        </>
      ) : null}
    </header>
  );
}

const TopbarOverflowIcon = MoreHorizontal;

export { Topbar, TopbarOverflowIcon, TopbarSlotProvider };
export type { TopbarProps, TopbarSlotProviderProps };
