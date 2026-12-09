import { Button, StateGlyph, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { FileDiff, PanelLeft, PanelRight, Puzzle, type LucideIcon } from "@compozy/ui/icons";

import { cmdPaletteIconRegistry } from "@/systems/os/lib/cmd-palette-icons";

/**
 * A host panel toggle's accessible name: "Open"/"Close" plus the panel, or one fixed `name` (the
 * Changes toggle reads "Changes" either way; `aria-pressed` carries its state).
 */
const PANELS = {
  sidebar: { label: "sessions sidebar", testId: "session-sidebar-toggle", Glyph: PanelLeft },
  review: { name: "Changes", testId: "session-review-toggle", Glyph: FileDiff },
  inspector: { label: "context sidebar", testId: "session-inspector-toggle", Glyph: PanelRight },
} as const;

/** The glyph for an icon token that the registry does not list. */
const UNLISTED_ICON = "puzzle";
const MAX_SHOWN_COUNT = 99;

interface HostPanelToggleProps {
  /** A fixed host panel with its own glyph and name. */
  panel: keyof typeof PANELS;
  open: boolean;
  onToggle: () => void;
}

interface NamedPanelToggleProps {
  /** A lowercase Lucide token from the command palette icon registry. Unlisted tokens show `puzzle`. */
  icon: string;
  name: string;
  /** Items in the panel. Zero or absent renders the icon-only size. */
  count?: number;
  /** Something in the panel waits for the operator. */
  attention?: boolean;
  /** The effective keymap chord, shown in the tooltip. */
  shortcut?: string;
  open: boolean;
  onToggle: () => void;
  testId?: string;
}

export type SessionPanelToggleProps = HostPanelToggleProps | NamedPanelToggleProps;

function panelName(panel: (typeof PANELS)[keyof typeof PANELS], open: boolean): string {
  return "name" in panel ? panel.name : `${open ? "Close" : "Open"} ${panel.label}`;
}

function resolveIcon(token: string): { Glyph: LucideIcon; token: string } {
  const Glyph = cmdPaletteIconRegistry[token];
  return Glyph ? { Glyph, token } : { Glyph: Puzzle, token: UNLISTED_ICON };
}

function namedLabel(name: string, count: number, attention: boolean): string {
  const parts = [name];
  if (count > 0) parts.push(String(count));
  if (attention) parts.push("needs you");
  return parts.join(", ");
}

function NamedPanelToggle({
  icon,
  name,
  count = 0,
  attention = false,
  shortcut,
  open,
  onToggle,
  testId = "session-panel-toggle",
}: NamedPanelToggleProps) {
  const { Glyph, token } = resolveIcon(icon);
  const hasCount = count > 0;
  const size = hasCount ? "sm" : "icon-sm";
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size={size}
            aria-label={namedLabel(name, count, attention)}
            // Pressed reads as the glyph in brand ink with no plate, from the quiet variant.
            aria-pressed={open}
            data-state={open ? "open" : "closed"}
            data-size={size}
            data-attention={attention ? "true" : undefined}
            data-testid={testId}
            onClick={onToggle}
          />
        }
      >
        <Glyph aria-hidden="true" className="size-4" data-icon={token} />
        {hasCount ? (
          <span className="text-micro tabular-nums" data-testid={`${testId}-count`}>
            {count > MAX_SHOWN_COUNT ? `${MAX_SHOWN_COUNT}+` : count}
          </span>
        ) : null}
        {attention ? (
          <StateGlyph
            aria-hidden="true"
            data-testid={`${testId}-attention`}
            size="sm"
            state="attention"
          />
        ) : null}
      </TooltipTrigger>
      <TooltipContent>{shortcut ? `${name} · ${shortcut}` : name}</TooltipContent>
    </Tooltip>
  );
}

function HostPanelToggle({ panel, open, onToggle }: HostPanelToggleProps) {
  const { testId, Glyph } = PANELS[panel];
  const name = panelName(PANELS[panel], open);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-sm"
            aria-label={name}
            // Pressed reads as the glyph in brand ink with no plate, from the quiet variant.
            aria-pressed={open}
            data-state={open ? "open" : "closed"}
            data-testid={testId}
            onClick={onToggle}
          />
        }
      >
        <Glyph aria-hidden="true" className="size-4" />
      </TooltipTrigger>
      <TooltipContent>{name}</TooltipContent>
    </Tooltip>
  );
}

/**
 * A session head panel toggle. `panel` names a fixed host panel (sidebar, Changes, context). The
 * named form serves every other panel (side chats, extension panels): an icon token, a name, an
 * optional count and attention mark, and the chord in the tooltip.
 */
export function SessionPanelToggle(props: SessionPanelToggleProps) {
  return "panel" in props ? <HostPanelToggle {...props} /> : <NamedPanelToggle {...props} />;
}
