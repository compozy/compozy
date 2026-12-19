import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { PillGroup, Switch, type PillGroupItem } from "@compozy/ui";

import { FontPicker } from "./font-picker";
import { LanguageSetting } from "./language-setting";
import { WallpaperPicker } from "./wallpaper-picker";
import type { OsWallpaper } from "../../lib/os-types";
import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";
import { SettingsPageFrame } from "@/systems/settings/components/settings-page-frame";
import type { FontAppearance, FontRole } from "@/systems/theme/lib/font-appearance";
import {
  LETTER_SPACING_STEPS,
  TEXT_SIZE_STEPS,
  type LetterSpacing,
  type TextSize,
  type TypeAppearance,
} from "@/systems/theme/lib/type-appearance";
import type { ThemePreference } from "@/systems/theme/types";

export interface AppearanceSettingsPaneViewProps {
  theme: ThemePreference;
  onThemeChange: (theme: ThemePreference) => void;
  reduceMotion: boolean;
  /** The system's reduced-motion preference, which wins over the toggle while on. */
  systemReducedMotion: boolean;
  onReduceMotionChange: (reduceMotion: boolean) => void;
  fonts: FontAppearance;
  onFontChange: (role: FontRole, family: string) => void;
  type: TypeAppearance;
  /** Receives only the step that changed. */
  onTypeChange: (patch: Partial<TypeAppearance>) => void;
  wallpaper: OsWallpaper;
  onWallpaperChange: (wallpaper: OsWallpaper) => void;
  /** Opens one font list on mount (prototype states that review the open picker). */
  openFontPicker?: FontRole;
}

/**
 * The Appearance pane (US-015): this browser's theme (light, dark, or follow
 * the system), the daemon-wide text settings — Interface and Code fonts
 * (#984), text size and letter spacing — shell-session wallpaper, and the
 * in-product reduced-motion preference. The system reduced-motion preference
 * always wins over the toggle (US-015.EC-1).
 */
export function AppearanceSettingsPaneView({
  theme,
  onThemeChange,
  reduceMotion,
  systemReducedMotion,
  onReduceMotionChange,
  fonts,
  onFontChange,
  type,
  onTypeChange,
  wallpaper,
  onWallpaperChange,
  openFontPicker,
}: AppearanceSettingsPaneViewProps) {
  const locale = useLocale();
  const THEMES: ReadonlyArray<PillGroupItem<ThemePreference>> = [
    {
      value: "light",
      label: m.shell_apps_light({}, { locale }),
      testId: "os-appearance-theme-light",
    },
    { value: "dark", label: m.shell_apps_dark({}, { locale }), testId: "os-appearance-theme-dark" },
    {
      value: "system",
      label: m.shell_apps_system({}, { locale }),
      testId: "os-appearance-theme-system",
    },
  ];

  const TEXT_SIZES: ReadonlyArray<PillGroupItem<TextSize>> = TEXT_SIZE_STEPS.map(step => ({
    value: step.value,
    label: step.label(locale),
    testId: `os-appearance-text-size-${step.value}`,
  }));

  const LETTER_SPACINGS: ReadonlyArray<PillGroupItem<LetterSpacing>> = LETTER_SPACING_STEPS.map(
    step => ({
      value: step.value,
      label: step.label(locale),
      testId: `os-appearance-letter-spacing-${step.value}`,
    })
  );

  return (
    <SettingsPageFrame slug="appearance">
      <div className="flex flex-col gap-6" data-testid="os-appearance-pane">
        <SettingsGroup>
          <LanguageSetting />
        </SettingsGroup>
        <SettingsGroup title={m.shell_apps_theme_and_motion({}, { locale })}>
          <SettingRow
            control={
              <PillGroup<ThemePreference>
                data-testid="os-appearance-theme"
                items={THEMES}
                value={theme}
                onChange={onThemeChange}
              />
            }
            data-testid="os-appearance-theme-row"
            help={m.shell_apps_system_follows_your_computers_light_or_dark_setting({}, { locale })}
            label={m.shell_apps_theme({}, { locale })}
          />
          <SettingRow
            control={
              <Switch
                checked={reduceMotion}
                data-testid="os-appearance-reduce-motion"
                onCheckedChange={checked => onReduceMotionChange(checked === true)}
              />
            }
            data-testid="os-appearance-reduce-motion-row"
            description={
              systemReducedMotion
                ? m.shell_apps_your_system_already_prefers_reduced_motion_that_preference(
                    {},
                    { locale }
                  )
                : undefined
            }
            help={
              systemReducedMotion
                ? undefined
                : m.shell_apps_window_and_dock_animations_become_instant({}, { locale })
            }
            label={m.shell_apps_reduce_motion({}, { locale })}
          />
        </SettingsGroup>
        <SettingsGroup
          description={m.shell_apps_text_settings_apply_to_every_app_connected_to({}, { locale })}
          title={m.shell_apps_text({}, { locale })}
        >
          <SettingRow
            control={
              <FontPicker
                data-testid="os-appearance-font-sans"
                defaultOpen={openFontPicker === "sans"}
                label={m.shell_apps_interface_font({}, { locale })}
                role="sans"
                value={fonts.sans}
                onChange={family => onFontChange("sans", family)}
              />
            }
            data-testid="os-appearance-font-sans-row"
            help={m.shell_apps_menus_lists_and_conversations({}, { locale })}
            label={m.shell_apps_interface({}, { locale })}
          />
          <SettingRow
            control={
              <FontPicker
                data-testid="os-appearance-font-mono"
                defaultOpen={openFontPicker === "mono"}
                label={m.shell_apps_code_font({}, { locale })}
                role="mono"
                value={fonts.mono}
                onChange={family => onFontChange("mono", family)}
              />
            }
            data-testid="os-appearance-font-mono-row"
            help={m.shell_apps_code_blocks_diffs_paths_and_the_terminal({}, { locale })}
            label={m.shell_apps_code({}, { locale })}
          />
          <SettingRow
            control={
              <PillGroup<TextSize>
                data-testid="os-appearance-text-size"
                items={TEXT_SIZES}
                value={type.size}
                onChange={size => onTypeChange({ size })}
              />
            }
            data-testid="os-appearance-text-size-row"
            help={m.shell_apps_scales_all_text_in_the_app_the_terminal({}, { locale })}
            label={m.shell_apps_text_size({}, { locale })}
          />
          <SettingRow
            control={
              <PillGroup<LetterSpacing>
                data-testid="os-appearance-letter-spacing"
                items={LETTER_SPACINGS}
                value={type.spacing}
                onChange={spacing => onTypeChange({ spacing })}
              />
            }
            data-testid="os-appearance-letter-spacing-row"
            help={m.shell_apps_space_between_letters_in_interface_text({}, { locale })}
            label={m.shell_apps_letter_spacing({}, { locale })}
          />
        </SettingsGroup>
        <SettingsGroup bare title={m.shell_apps_wallpaper({}, { locale })}>
          <WallpaperPicker value={wallpaper} onChange={onWallpaperChange} />
        </SettingsGroup>
      </div>
    </SettingsPageFrame>
  );
}
