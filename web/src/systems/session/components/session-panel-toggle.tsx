import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/transcript";
import { Button, cn, StateGlyph, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import {
  AlertCircle,
  FileDiff,
  PanelLeft,
  PanelRight,
  Puzzle,
  type LucideIcon,
} from "@compozy/ui/icons";

import { cmdPaletteIconRegistry } from "@/systems/os/lib/cmd-palette-icons";

/**
 * A host panel toggle's accessible name: "Open"/"Close" plus the panel, or one fixed `name` (the
 * Changes toggle reads "Changes" either way; `aria-pressed` carries its state).
 */
const PANELS = (locale: Locale) =>
  ({
    sidebar: {
      get label() {
        return m.transcript_sessions_sidebar({}, { locale });
      },
      testId: "session-sidebar-toggle",
      Glyph: PanelLeft,
    },
    review: {
      get name() {
        return m.transcript_changes({}, { locale });
      },
      testId: "session-review-toggle",
      Glyph: FileDiff,
    },
    inspector: {
      get label() {
        return m.transcript_context_sidebar({}, { locale });
      },
      testId: "session-inspector-toggle",
      Glyph: PanelRight,
    },
  }) as const;

/** The glyph for an icon token that the registry does not list. */
const UNLISTED_ICON = "puzzle";
const MAX_SHOWN_COUNT = 99;

interface HostPanelToggleProps {
  /** A fixed host panel with its own glyph and name. */
  panel: keyof ReturnType<typeof PANELS>;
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
  /** The panel cannot run now; the tooltip explains why and the toggle reads muted. */
  unhealthyReason?: string;
  open: boolean;
  onToggle: () => void;
  testId?: string;
}

export type SessionPanelToggleProps = HostPanelToggleProps | NamedPanelToggleProps;

function panelName(
  panel: ReturnType<typeof PANELS>[keyof ReturnType<typeof PANELS>],
  open: boolean,
  locale: Locale
): string {
  return "name" in panel
    ? panel.name
    : `${open ? m.transcript_close({}, { locale }) : m.transcript_open({}, { locale })} ${panel.label}`;
}

function resolveIcon(token: string): { Glyph: LucideIcon; token: string } {
  if (!Object.hasOwn(cmdPaletteIconRegistry, token)) {
    return { Glyph: Puzzle, token: UNLISTED_ICON };
  }
  return { Glyph: cmdPaletteIconRegistry[token], token };
}

function namedLabel(
  name: string,
  count: number,
  attention: boolean,
  unhealthyReason: string | undefined,
  locale: Locale
): string {
  if (unhealthyReason)
    return m.transcript_name_unavailable_unhealthy_reason(
      {
        name,
        unhealthy_reason: unhealthyReason,
      },
      { locale }
    );
  const parts = [name];
  if (count > 0) parts.push(String(count));
  if (attention) parts.push(m.transcript_needs_you({}, { locale }));
  return parts.join(", ");
}

/** An unhealthy panel shows only its alert mark. Else the count, then the attention glyph. */
function NamedToggleMarks({
  count,
  attention,
  unhealthyReason,
  testId,
}: {
  count: number;
  attention: boolean;
  unhealthyReason: string | undefined;
  testId: string;
}) {
  if (unhealthyReason) {
    return (
      <AlertCircle
        aria-hidden="true"
        className="size-3 shrink-0 text-destructive"
        data-testid={`${testId}-unhealthy`}
      />
    );
  }
  return (
    <>
      {count > 0 ? (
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
    </>
  );
}

function NamedToggleTooltip({
  name,
  shortcut,
  unhealthyReason,
}: Pick<NamedPanelToggleProps, "name" | "shortcut" | "unhealthyReason">) {
  if (unhealthyReason) {
    return (
      <span className="flex max-w-68 flex-col gap-0.5 whitespace-normal">
        <span className="font-medium">{name}</span>
        <span className="text-micro text-muted-foreground">{unhealthyReason}</span>
      </span>
    );
  }
  return shortcut ? `${name} · ${shortcut}` : name;
}

function NamedPanelToggle({
  icon,
  name,
  count = 0,
  attention = false,
  shortcut,
  unhealthyReason,
  open,
  onToggle,
  testId = "session-panel-toggle",
}: NamedPanelToggleProps) {
  const locale = useLocale();

  const { Glyph, token } = resolveIcon(icon);
  const size = count > 0 || unhealthyReason ? "sm" : "icon-sm";
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size={size}
            aria-label={namedLabel(name, count, attention, unhealthyReason, locale)}
            className={cn(unhealthyReason && !open && "text-muted-foreground")}
            // Pressed reads as the glyph in brand ink with no plate, from the quiet variant.
            aria-pressed={open}
            data-state={open ? "open" : "closed"}
            data-size={size}
            data-attention={attention ? "true" : undefined}
            data-unhealthy={unhealthyReason ? "true" : undefined}
            data-testid={testId}
            onClick={onToggle}
          />
        }
      >
        <Glyph aria-hidden="true" className="size-4" data-icon={token} />
        <NamedToggleMarks
          attention={attention}
          count={count}
          testId={testId}
          unhealthyReason={unhealthyReason}
        />
      </TooltipTrigger>
      <TooltipContent>
        <NamedToggleTooltip name={name} shortcut={shortcut} unhealthyReason={unhealthyReason} />
      </TooltipContent>
    </Tooltip>
  );
}

function HostPanelToggle({ panel, open, onToggle }: HostPanelToggleProps) {
  const locale = useLocale();

  const { testId, Glyph } = PANELS(locale)[panel];
  const name = panelName(PANELS(locale)[panel], open, locale);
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
