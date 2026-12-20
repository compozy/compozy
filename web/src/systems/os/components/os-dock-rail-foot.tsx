import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Settings } from "@compozy/ui/icons";

import { Icon, ThemeToggle, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { useThemePreference } from "@/systems/theme";
import { useIntentPreload } from "@/hooks/use-intent-preload";

import { usePaletteCommand } from "../hooks/use-palette-registry";
import { OsLanguageMenu } from "./os-language-menu";
import { OsRailButton } from "./os-dock";

export interface OsRailFootProps {
  /** Profile switcher, supplied by the shell; it owns its own reads. */
  profileSwitcher?: React.ReactNode;
  onOpenSettings: () => void;
  onPreloadSettings?: () => void | Promise<unknown>;
  /** Tooltip side: beside the rail, or above the compact tab bar. */
  tipSide?: "right" | "top";
}

/**
 * The rail foot (shell-rail v2 `.rail-foot`, D6): language, profile switcher, then the
 * light/dark toggle, then Settings — each a 40px rail item. Compact renders the
 * same controls at the end of the bottom tab bar.
 */
export function OsRailFoot({
  profileSwitcher,
  onOpenSettings,
  onPreloadSettings,
  tipSide = "right",
}: OsRailFootProps) {
  const locale = useLocale();
  const theme = useThemePreference();
  const settingsCommand = usePaletteCommand("settings.general");
  const intent = useIntentPreload(
    onPreloadSettings ?? skipPreload,
    !!onPreloadSettings && settingsCommand?.available === true
  );
  return (
    <>
      <OsLanguageMenu side={tipSide} />
      {profileSwitcher}
      <Tooltip>
        <TooltipTrigger
          render={
            <ThemeToggle resolvedTheme={theme.resolvedTheme} onClick={theme.toggleResolved} />
          }
        />
        <TooltipContent side={tipSide} sideOffset={10}>
          {theme.resolvedTheme === "dark"
            ? m.shell_light_mode({}, { locale })
            : m.shell_dark_mode({}, { locale })}
        </TooltipContent>
      </Tooltip>
      <OsRailButton
        {...intent}
        data-slot="os-rail-settings"
        label={m.shell_settings({}, { locale })}
        tipSide={tipSide}
        disabled={settingsCommand?.available !== true}
        onClick={onOpenSettings}
      >
        <Icon as={Settings} className="size-4" />
      </OsRailButton>
    </>
  );
}

function skipPreload(): void {}
