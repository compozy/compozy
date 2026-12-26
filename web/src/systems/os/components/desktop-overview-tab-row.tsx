import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { StateGlyph, cn } from "@compozy/ui";
import type { PointerEvent } from "react";

import type { SessionPayload } from "@/systems/session";

import type { OsWindow } from "../lib/os-types";
import { useOsWindowTitle } from "../hooks/use-os-window-title";
import { tabSignal, windowSessionSignal } from "../lib/tab-signal";
import { OsTabTiles } from "./os-tab";

export interface DesktopOverviewTabRowProps {
  tabId: string;
  /** Members in reading order, lead first. */
  members: readonly OsWindow[];
  /** The tab this client shows on its desktop. */
  active: boolean;
  disabled?: boolean;
  sessionOf: (win: OsWindow) => SessionPayload | undefined;
  onChoose: () => void;
  /** Starts a drag of the whole tab toward another desktop's card. */
  onPointerDown?: (event: PointerEvent<HTMLElement>) => void;
}

/**
 * One tab on a desktop card: its icon tiles, the lead window's title, the member count of a
 * split and the loudest signal. Choosing it jumps to the tab; dragging it moves the tab.
 */
export function DesktopOverviewTabRow({
  tabId,
  members,
  active,
  disabled = false,
  sessionOf,
  onChoose,
  onPointerDown,
}: DesktopOverviewTabRowProps) {
  const locale = useLocale();
  const lead = members[0]!;
  const title = useOsWindowTitle(lead, sessionOf(lead));
  const signal = tabSignal(
    members.map(member => windowSessionSignal(member, sessionOf(member), locale))
  );
  const label =
    members.length > 1
      ? m.shell_and_more({ title, detail: members.length - 1 }, { locale })
      : title;
  return (
    <button
      aria-current={active ? "true" : undefined}
      aria-label={m.shell_go_to({ label }, { locale })}
      className={cn(
        "flex h-7 w-full min-w-0 items-center gap-2 rounded-sm px-1 text-start text-small-body outline-none select-none hover:bg-fg/7 focus-visible:shadow-focus-ring disabled:cursor-not-allowed",
        active ? "bg-selected font-medium text-fg" : "text-fg-2"
      )}
      data-slot="desktop-overview-tab"
      data-tab-id={tabId}
      disabled={disabled}
      onClick={onChoose}
      onPointerDown={onPointerDown}
      type="button"
    >
      <span className="flex w-8 shrink-0">
        <OsTabTiles members={members} sessionOf={sessionOf} />
      </span>
      <span className="min-w-0 flex-1 truncate">{title}</span>
      {members.length > 1 ? (
        <span className="text-meta text-subtle tabular-nums">{members.length}</span>
      ) : null}
      {signal ? <StateGlyph label={signal.label} size="sm" state={signal.state} /> : null}
    </button>
  );
}
