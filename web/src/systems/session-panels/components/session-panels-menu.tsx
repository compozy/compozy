import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuLabel,
  DropdownMenuTrigger,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Puzzle } from "@compozy/ui/icons";

import { PanelIcon } from "./panel-icon";

const MAX_SHOWN_COUNT = 99;

/** One extension panel row of the head menu. */
export interface SessionPanelsMenuItem {
  id: string;
  title: string;
  /** A lowercase Lucide token from the command palette icon registry. */
  icon: string;
  /** Items in the panel. Zero shows no count. */
  count: number;
  /** Something in the panel waits for the operator. */
  attention: boolean;
  /** The panel cannot run now. The row is disabled and its name carries the reason. */
  unhealthyReason?: string;
}

export interface SessionPanelsMenuProps {
  items: readonly SessionPanelsMenuItem[];
  /** The open extension panel; null when no extension panel is open. */
  openId: string | null;
  /** Opens a closed panel, or closes the open panel. */
  onToggle: (panelId: string) => void;
  /** The effective `session.panel.toggle` chord, shown in the trigger tooltip. */
  shortcut?: string;
}

function itemLabel(item: SessionPanelsMenuItem, locale: Locale): string {
  if (item.unhealthyReason)
    return m.panels_title_unavailable_unhealthy_reason(
      { title: item.title, unhealthy_reason: item.unhealthyReason },
      { locale }
    );
  const parts = [item.title];
  if (item.count > 0) parts.push(String(item.count));
  if (item.attention) parts.push(m.panels_needs_you_2({}, { locale }));
  return parts.join(", ");
}

function ItemMarks({ item, testId }: { item: SessionPanelsMenuItem; testId: string }) {
  const locale = useLocale();

  if (item.unhealthyReason) {
    return (
      <span className="ml-auto text-muted-foreground" data-testid={`${testId}-unhealthy`}>
        {m.panels_unavailable({}, { locale })}
      </span>
    );
  }
  if (item.count === 0 && !item.attention) return null;
  return (
    <span className="ml-auto flex items-center gap-1.5">
      {item.count > 0 ? (
        <span
          className="text-micro tabular-nums text-muted-foreground"
          data-testid={`${testId}-count`}
        >
          {item.count > MAX_SHOWN_COUNT ? `${MAX_SHOWN_COUNT}+` : item.count}
        </span>
      ) : null}
      {item.attention ? (
        <StateGlyph
          aria-hidden="true"
          data-testid={`${testId}-attention`}
          size="sm"
          state="attention"
        />
      ) : null}
    </span>
  );
}

/**
 * The session head's one extension panels control: a puzzle trigger and a menu with one
 * checkable row per panel. Selecting a closed panel opens it, and selecting the open panel
 * closes it. The trigger shows a mark when a panel needs the operator.
 */
export function SessionPanelsMenu({ items, openId, onToggle, shortcut }: SessionPanelsMenuProps) {
  const locale = useLocale();
  const menuName = m.panels_extension_panels({}, { locale });

  const [open, setOpen] = useState(false);
  if (items.length === 0) return null;
  const attention = items.some(item => item.attention && !item.unhealthyReason);
  const selected = openId !== null && items.some(item => item.id === openId);
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <Tooltip disabled={open}>
        <TooltipTrigger
          render={
            <DropdownMenuTrigger
              render={
                <Button
                  type="button"
                  variant="quiet"
                  size="icon-sm"
                  aria-label={menuName}
                  aria-description={
                    attention ? m.panels_a_panel_needs_attention({}, { locale }) : undefined
                  }
                  // Pressed reads as the glyph in brand ink with no plate, from the quiet variant.
                  aria-pressed={selected}
                  className="relative data-popup-open:bg-surface-2"
                  data-attention={attention ? "true" : undefined}
                  data-testid="session-panels-menu"
                />
              }
            />
          }
        >
          <Puzzle aria-hidden="true" className="size-4" />
          {attention ? (
            <span
              aria-hidden="true"
              className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-attn"
              data-testid="session-panels-menu-attention"
            />
          ) : null}
        </TooltipTrigger>
        <TooltipContent side="bottom">
          {shortcut ? `${menuName} · ${shortcut}` : menuName}
        </TooltipContent>
      </Tooltip>
      <DropdownMenuContent align="end" className="w-60" aria-label={menuName}>
        <DropdownMenuGroup>
          <DropdownMenuLabel>{menuName}</DropdownMenuLabel>
          {items.map(item => {
            const testId = `session-panel-toggle-${item.id}`;
            return (
              <DropdownMenuCheckboxItem
                aria-label={itemLabel(item, locale)}
                checked={openId === item.id}
                closeOnClick
                data-attention={item.attention ? "true" : undefined}
                data-testid={testId}
                data-unhealthy={item.unhealthyReason ? "true" : undefined}
                disabled={Boolean(item.unhealthyReason) && openId !== item.id}
                key={item.id}
                onCheckedChange={() => onToggle(item.id)}
              >
                <PanelIcon aria-hidden="true" className="text-subtle" token={item.icon} />
                <span className="min-w-0 truncate">{item.title}</span>
                <ItemMarks item={item} testId={testId} />
              </DropdownMenuCheckboxItem>
            );
          })}
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
