import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import {
  Archive,
  Bookmark,
  Bot,
  ChevronsDownUp,
  ChevronsUpDown,
  Pin,
  type LucideIcon,
} from "@compozy/ui/icons";

import {
  Button,
  Icon,
  StatusDot,
  Toggle,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import { workspaceWorkingLabel } from "@/systems/workspace/labels";

import { useToggleAnnouncement } from "../../hooks/use-toggle-announcement";
import type { AlwaysOnScopeSignal } from "../../lib/always-on-scope";
import {
  SESSION_ALWAYS_ON_COPY,
  SESSION_ARCHIVED_COPY,
  SESSION_LATER_COPY,
  SESSION_PINNED_COPY,
  needsYouLabel,
} from "../../lib/session-toolbar-copy";

interface ToolbarToggleCopy {
  controlName: string;
  tooltipOn: string;
  tooltipOff: string;
  liveOn: string;
  liveOff: string;
}

interface ToolbarToggleProps {
  copy: ToolbarToggleCopy;
  icon: LucideIcon;
  on: boolean;
  busy: boolean;
  onChange: (on: boolean) => void;
  slot: string;
  testId: string;
  /** A quiet population count beside the icon; nothing renders at zero or while unknown. */
  count?: number;
  /**
   * Whether turning off announces the off words. False while another shelf took over, so a switch
   * between shelves announces only the destination, through the toggle that turned on.
   */
  announceOff?: boolean;
  /**
   * What the population hides while the toggle is off: the needs-you or working dot, and its words
   * in the control's name. Nothing renders while the toggle is on: its rows carry the signal.
   */
  signal?: { tone: "needs_you" | "working"; label: string } | null;
}

/** The quiet population count beside a toggle's icon: none at zero or while unknown, capped at 99+. */
function toolbarToggleCount(count: number | undefined): string | null {
  if (count === undefined || !(count > 0)) return null;
  return count > 99 ? "99+" : String(count);
}

/** The signal dot and count a toggle shows beside its icon. */
function ToolbarToggleMarks({
  count,
  signal,
  slot,
  testId,
}: {
  count: string | null;
  signal: ToolbarToggleProps["signal"];
  slot: string;
  testId: string;
}) {
  return (
    <>
      {signal ? (
        <StatusDot
          data-slot={`${slot}-${signal.tone}`}
          size="sm"
          tone={signal.tone === "needs_you" ? "attn" : "success"}
        />
      ) : null}
      {count ? (
        <span
          className="text-eyebrow tabular-nums @max-[285px]/sessions:hidden"
          data-testid={`${testId}-count`}
        >
          {count}
        </span>
      ) : null}
    </>
  );
}

/**
 * One icon button in the list toolbar that always means one mode.
 *
 * Busy is `aria-disabled` rather than `disabled` so the control keeps focus and
 * its tooltip while a write is in flight.
 */
function ToolbarToggle({
  copy,
  icon,
  on,
  busy,
  onChange,
  slot,
  testId,
  count,
  announceOff,
  signal,
}: ToolbarToggleProps) {
  const shownCount = toolbarToggleCount(count);
  const shownSignal = on ? null : (signal ?? null);
  const controlName = [copy.controlName, shownCount, shownSignal?.label]
    .filter(part => part)
    .join(", ");
  const announcement = useToggleAnnouncement(copy, on, announceOff);

  const handlePressedChange = (next: boolean) => {
    if (busy) return;
    onChange(next);
  };

  return (
    <span className={cn("inline-flex shrink-0", busy && "cursor-not-allowed")} data-slot={slot}>
      <Tooltip>
        <TooltipTrigger
          render={
            <Toggle
              aria-disabled={busy || undefined}
              aria-label={controlName}
              className={cn(
                "size-7 min-w-7 p-0 text-muted-foreground hover:bg-surface-2 hover:text-fg",
                (shownCount || shownSignal) && "w-auto gap-1 px-1.5",
                // Pressed is the plate of a selected row on this rail, a step past hover — never a ring.
                "aria-pressed:bg-selected aria-pressed:text-fg",
                "data-[state=on]:bg-selected data-[state=on]:text-fg",
                "aria-disabled:hover:bg-transparent aria-disabled:hover:text-muted-foreground",
                "aria-disabled:aria-pressed:text-fg",
                busy && "opacity-50"
              )}
              data-testid={testId}
              onPressedChange={handlePressedChange}
              pressed={on}
            >
              <Icon as={icon} size="lg" />
              <ToolbarToggleMarks
                count={shownCount}
                signal={shownSignal}
                slot={slot}
                testId={testId}
              />
            </Toggle>
          }
        />
        <TooltipContent align="start" side="bottom">
          {on ? copy.tooltipOn : copy.tooltipOff}
          {shownCount ? " · " + shownCount : null}
        </TooltipContent>
      </Tooltip>
      <span aria-live="polite" className="sr-only">
        {announcement}
      </span>
    </span>
  );
}

export interface SessionArchivedToggleProps {
  archived: boolean;
  /** See `ToolbarToggleProps.announceOff`. */
  announceOff?: boolean;
  onArchivedChange: (archived: boolean) => void;
  testId: string;
}

/** Session-list contents: the active catalog, or the archive. */
export function SessionArchivedToggle({
  archived,
  announceOff,
  onArchivedChange,
  testId,
}: SessionArchivedToggleProps) {
  const locale = useLocale();

  return (
    <ToolbarToggle
      copy={SESSION_ARCHIVED_COPY(locale)}
      icon={Archive}
      on={archived}
      busy={false}
      announceOff={announceOff}
      onChange={onArchivedChange}
      slot="session-archived-toggle"
      testId={testId}
    />
  );
}

export interface SessionLaterToggleProps {
  later: boolean;
  /** See `ToolbarToggleProps.announceOff`. */
  announceOff?: boolean;
  onLaterChange: (later: boolean) => void;
  /** Sessions parked in Later across the list's scope; `undefined` until the count loads. */
  count?: number;
  testId: string;
}

/** Session-list contents: the active catalog, or the sessions parked in Later. */
export function SessionLaterToggle({
  later,
  announceOff,
  onLaterChange,
  count,
  testId,
}: SessionLaterToggleProps) {
  const locale = useLocale();

  return (
    <ToolbarToggle
      copy={SESSION_LATER_COPY(locale)}
      count={count}
      icon={Bookmark}
      on={later}
      busy={false}
      announceOff={announceOff}
      onChange={onLaterChange}
      slot="session-later-toggle"
      testId={testId}
    />
  );
}

export interface SessionPinnedToggleProps {
  pinned: boolean;
  /** See `ToolbarToggleProps.announceOff`. */
  announceOff?: boolean;
  onPinnedChange: (pinned: boolean) => void;
  /** Pins the list's Pinned read holds; `undefined` while it is not read (the archive, Later). */
  count?: number;
  testId: string;
}

/** Session-list contents: the active catalog, or only the pinned sessions (#2136). */
export function SessionPinnedToggle({
  pinned,
  announceOff,
  onPinnedChange,
  count,
  testId,
}: SessionPinnedToggleProps) {
  const locale = useLocale();

  return (
    <ToolbarToggle
      copy={SESSION_PINNED_COPY(locale)}
      count={count}
      icon={Pin}
      on={pinned}
      busy={false}
      announceOff={announceOff}
      onChange={onPinnedChange}
      slot="session-pinned-toggle"
      testId={testId}
    />
  );
}

export interface SessionAlwaysOnToggleProps {
  alwaysOn: boolean;
  /** See `ToolbarToggleProps.announceOff`. */
  announceOff?: boolean;
  onAlwaysOnChange: (alwaysOn: boolean) => void;
  /** Every computer's agents in the list's scope; `undefined` until their instances load. */
  agents?: AlwaysOnScopeSignal;
  testId: string;
}

/** The needs-you or working words a closed population announces (US-004 precedence). */
function alwaysOnToggleSignal(
  agents: AlwaysOnScopeSignal | undefined,
  locale: Locale
): ToolbarToggleProps["signal"] {
  if (agents?.signal === "needs_you") {
    return { tone: "needs_you", label: needsYouLabel(agents.needsYou, locale) };
  }
  if (agents?.signal === "working") {
    return { tone: "working", label: workspaceWorkingLabel(agents.working, locale) };
  }
  return null;
}

/** Session-list contents: the active catalog, or only the always-on agents in scope (#2471). */
export function SessionAlwaysOnToggle({
  alwaysOn,
  announceOff,
  onAlwaysOnChange,
  agents,
  testId,
}: SessionAlwaysOnToggleProps) {
  const locale = useLocale();

  return (
    <ToolbarToggle
      copy={SESSION_ALWAYS_ON_COPY(locale)}
      count={agents?.count}
      icon={Bot}
      on={alwaysOn}
      busy={false}
      announceOff={announceOff}
      onChange={onAlwaysOnChange}
      signal={alwaysOnToggleSignal(agents, locale)}
      slot="session-always-on-toggle"
      testId={testId}
    />
  );
}

export interface SessionFoldAllButtonProps {
  /** Collapse all is on: folders, groups, child session lists and subagent lists. */
  allCollapsed: boolean;
  onAllCollapsedChange: (collapsed: boolean) => void;
  testId: string;
  className?: string;
}

/** Collapse all or Expand all; the name and the glyph say what a click will do. */
export function SessionFoldAllButton({
  allCollapsed,
  onAllCollapsedChange,
  testId,
  className,
}: SessionFoldAllButtonProps) {
  const locale = useLocale();

  const label = allCollapsed
    ? m.session_sidebar_expand_all({}, { locale })
    : m.session_sidebar_collapse_all({}, { locale });
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={label}
            className={cn("shrink-0", className)}
            data-testid={`${testId}-collapse-all`}
            onClick={() => onAllCollapsedChange(!allCollapsed)}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Icon as={allCollapsed ? ChevronsUpDown : ChevronsDownUp} size="sm" />
      </TooltipTrigger>
      <TooltipContent side="bottom">{label}</TooltipContent>
    </Tooltip>
  );
}
