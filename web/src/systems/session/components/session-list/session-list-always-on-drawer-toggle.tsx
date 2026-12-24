import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Bot, ChevronDown, ChevronRight } from "@compozy/ui/icons";

import { Button, Icon, StatusDot, cn } from "@compozy/ui";

import { workspaceWorkingLabel } from "@/systems/workspace/labels";

import type { AlwaysOnScopeSignal } from "../../lib/always-on-scope";
import { needsYouLabel } from "../../lib/session-toolbar-copy";

export interface SessionListAlwaysOnDrawerToggleProps {
  agents: AlwaysOnScopeSignal;
  open: boolean;
  /** The open session belongs to an agent this closed drawer hides (US-004 AC-4). */
  current: boolean;
  onToggle: () => void;
  /** Id of the drawer block this toggle opens. */
  controlsId: string;
  testId: string;
}

/** The toolbar's count grammar: `99+` past 99. */
function shownCount(count: number): string {
  return count > 99 ? "99+" : String(count);
}

function signalLabel(agents: AlwaysOnScopeSignal, locale: Locale): string | null {
  if (agents.signal === "needs_you") return needsYouLabel(agents.needsYou, locale);
  if (agents.signal === "working") return workspaceWorkingLabel(agents.working, locale);
  return null;
}

/** "Always-on agents, 4, collapsed, 1 needs you" (US-004 AC-6). */
function alwaysOnDrawerToggleName(
  agents: AlwaysOnScopeSignal,
  open: boolean,
  locale: Locale
): string {
  const count = shownCount(agents.count);
  const state = open
    ? m.session_sidebar_always_on_drawer_expanded({}, { locale })
    : m.session_sidebar_always_on_drawer_collapsed({}, { locale });
  const signal = open ? null : signalLabel(agents, locale);
  return signal === null
    ? m.session_sidebar_always_on_drawer_name({ count, state }, { locale })
    : m.session_sidebar_always_on_drawer_name_signal({ count, state, signal }, { locale });
}

/**
 * A group header's always-on drawer toggle: Bot, count and chevron, a sibling of the group toggle
 * and the `+`. Closed, it keeps what it hides visible: the needs-you or working dot (the
 * collapsed-group grammar) and the selected plate when the open session is one of its agents.
 * Open, its rows carry both. It is a plain Tab stop, outside the group disclosure's arrow keys.
 */
export function SessionListAlwaysOnDrawerToggle({
  agents,
  open,
  current,
  onToggle,
  controlsId,
  testId,
}: SessionListAlwaysOnDrawerToggleProps) {
  const locale = useLocale();
  const selected = current && !open;
  const signal = open ? null : agents.signal;
  return (
    <Button
      type="button"
      variant="quiet"
      size="xs"
      aria-expanded={open}
      aria-controls={controlsId}
      aria-current={selected ? "page" : undefined}
      aria-label={alwaysOnDrawerToggleName(agents, open, locale)}
      className={cn("shrink-0 gap-1 px-1.5", selected && "bg-selected hover:bg-selected")}
      data-testid={testId}
      data-state={open ? "open" : "closed"}
      onClick={onToggle}
    >
      <Icon as={Bot} size="sm" />
      {signal === "needs_you" ? (
        <StatusDot tone="attn" size="sm" data-slot="always-on-drawer-needs-you" />
      ) : signal === "working" ? (
        <StatusDot tone="success" size="sm" data-slot="always-on-drawer-working" />
      ) : null}
      <span
        className="text-eyebrow tabular-nums @max-[285px]/sessions:hidden"
        data-testid={`${testId}-count`}
      >
        {shownCount(agents.count)}
      </span>
      <Icon as={open ? ChevronDown : ChevronRight} size="xs" />
    </Button>
  );
}
