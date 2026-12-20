import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Input, NativeSelect, Switch } from "@compozy/ui";
import { Monitor, SlidersHorizontal } from "@compozy/ui/icons";
import { SettingRow, SettingsGroup } from "@/systems/settings";
import { BrowserSettingLabel } from "./-browser-setting-label";
import {
  validSearch,
  validViewport,
  inRange,
  limits,
  type Preferences,
} from "./-browser/hooks/use-browser-preferences";

const presets: Record<string, string> = {
  "iphone-se": "iPhone SE",
  "iphone-xr": "iPhone XR",
  "iphone-12-pro": "iPhone 12 Pro",
  "iphone-14-pro-max": "iPhone 14 Pro Max",
  "pixel-7": "Pixel 7",
  "samsung-galaxy-s8-plus": "Galaxy S8+",
  "samsung-galaxy-s20-ultra": "Galaxy S20 Ultra",
  "ipad-mini": "iPad Mini",
  "ipad-air": "iPad Air",
  "ipad-pro": "iPad Pro",
  "surface-pro-7": "Surface Pro 7",
  "surface-duo": "Surface Duo",
  "galaxy-z-fold-5": "Galaxy Z Fold 5",
  "asus-zenbook-fold": "ASUS Zenbook Fold",
  "samsung-galaxy-a51-71": "Galaxy A51/71",
  "nest-hub": "Nest Hub",
  "nest-hub-max": "Nest Hub Max",
};
const searchEngines = ["DuckDuckGo", "Google", "Bing", "Brave", "Kagi", "Custom"];
const zoomSteps = [25, 33, 50, 67, 75, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300, 400, 500];

interface PreferenceProps {
  value: Preferences;
  update: (patch: Partial<Preferences>) => void;
  disabled: boolean;
}

export function BrowserPreferences({ value, update, disabled }: PreferenceProps) {
  const locale = useLocale();

  const remote = value.remote;
  return (
    <>
      <SettingsGroup
        title={
          <BrowserSettingLabel icon={SlidersHorizontal}>
            {m.web_routes_defaults({}, { locale })}
          </BrowserSettingLabel>
        }
      >
        <SettingRow
          label={m.web_routes_runtime({}, { locale })}
          description={m.web_routes_auto_uses_the_desktop_browser_when_available({}, { locale })}
          control={
            <NativeSelect
              disabled={disabled}
              value={value.default_runtime}
              onChange={event => update({ default_runtime: event.target.value })}
            >
              <option value="auto">{m.web_routes_auto({}, { locale })}</option>
              <option value="headless">{m.web_routes_headless({}, { locale })}</option>
            </NativeSelect>
          }
        />
        <SettingRow
          label={m.web_routes_open_links_in({}, { locale })}
          control={
            <NativeSelect
              disabled={disabled}
              value={value.link_target}
              onChange={event => update({ link_target: event.target.value })}
            >
              <option value="app">{m.web_routes_browser_app({}, { locale })}</option>
              <option value="system">{m.web_routes_system_browser({}, { locale })}</option>
            </NativeSelect>
          }
        />
        <SettingRow
          label={m.web_routes_open_terminal_links_in_browser({}, { locale })}
          description={m.web_routes_set_browser_in_new_terminal_sessions({}, { locale })}
          control={
            <Switch
              disabled={disabled}
              checked={value.terminal_open}
              onCheckedChange={terminal_open => update({ terminal_open })}
            />
          }
        />
        <SettingRow
          label={m.web_routes_enable_cookie_import({}, { locale })}
          control={
            <Switch
              disabled={disabled}
              checked={value.cookie_import_enabled}
              onCheckedChange={cookie_import_enabled => update({ cookie_import_enabled })}
            />
          }
        />
        <SettingRow
          label={m.web_routes_search_engine({}, { locale })}
          control={
            <NativeSelect
              disabled={disabled}
              value={value.search_engine}
              onChange={event => update({ search_engine: event.target.value })}
            >
              {searchEngines.map(item => (
                <option key={item} value={item.toLowerCase()}>
                  {item === "Custom" ? m.web_routes_custom({}, { locale }) : item}
                </option>
              ))}
            </NativeSelect>
          }
        />
        {value.search_engine === "custom" && (
          <SettingRow
            label={m.web_routes_search_url({}, { locale })}
            error={
              !validSearch(value.custom_search_url ?? "")
                ? m.web_routes_enter_an_http_or_https_url_with_s({}, { locale })
                : undefined
            }
            control={
              <Input
                disabled={disabled}
                value={value.custom_search_url ?? ""}
                placeholder="https://search.example/?q=%s"
                onChange={event => update({ custom_search_url: event.target.value })}
              />
            }
          />
        )}
        <DisplayPreferences value={value} update={update} disabled={disabled} />
        <SettingRow
          label={m.web_routes_keep_journal_entries({}, { locale })}
          description={m.web_routes_days_before_browser_deletes_old_entries({}, { locale })}
          error={
            !inRange(value.journal_retention_days, 1)
              ? m.web_routes_enter_a_positive_number_of_days({}, { locale })
              : undefined
          }
          control={
            <Input
              type="number"
              className="w-24"
              disabled={disabled}
              min={1}
              value={value.journal_retention_days || ""}
              onChange={event => update({ journal_retention_days: Number(event.target.value) })}
            />
          }
        />
      </SettingsGroup>
      <SettingsGroup
        title={
          <BrowserSettingLabel icon={Monitor}>
            {m.web_routes_remote_computers({}, { locale })}
          </BrowserSettingLabel>
        }
        description={m.web_routes_these_limits_apply_to_all_workspaces_on_this({}, { locale })}
      >
        <SettingRow
          label={m.web_routes_stream_remote_tabs({}, { locale })}
          control={
            <Switch
              disabled={disabled}
              checked={remote.enabled}
              onCheckedChange={enabled => update({ remote: { ...remote, enabled } })}
            />
          }
        />
        {limits.map(({ name, key, min, max, unit }) => (
          <SettingRow
            key={key}
            label={name({}, { locale })}
            description={min + "–" + max + " " + unit}
            error={
              !inRange(remote[key], min, max)
                ? m.web_routes_enter_a_whole_number_in_this_range({}, { locale })
                : undefined
            }
            control={
              <Input
                type="number"
                className="w-24"
                disabled={disabled || !remote.enabled}
                min={min}
                max={max}
                value={remote[key] || ""}
                onChange={event =>
                  update({ remote: { ...remote, [key]: Number(event.target.value) } })
                }
              />
            }
          />
        ))}
      </SettingsGroup>
    </>
  );
}

function DisplayPreferences({ value, update, disabled }: PreferenceProps) {
  const locale = useLocale();

  const viewport = value.default_viewport;
  const custom = viewport !== "fill" && !viewport.startsWith("preset:");
  const zoom = value.default_zoom;
  return (
    <>
      <SettingRow
        label={m.web_routes_viewport({}, { locale })}
        control={
          <NativeSelect
            disabled={disabled}
            value={custom ? "custom" : viewport}
            onChange={event =>
              update({
                default_viewport: event.target.value === "custom" ? "1280x720" : event.target.value,
              })
            }
          >
            <option value="fill">{m.web_routes_fill({}, { locale })}</option>
            {Object.entries(presets).map(([id, label]) => (
              <option key={id} value={"preset:" + id}>
                {label}
              </option>
            ))}
            {viewport.startsWith("preset:") && !Object.hasOwn(presets, viewport.slice(7)) && (
              <option value={viewport}>{viewport}</option>
            )}
            <option value="custom">{m.web_routes_custom({}, { locale })}</option>
          </NativeSelect>
        }
      />
      {custom && (
        <SettingRow
          label={m.web_routes_width_height({}, { locale })}
          error={
            validViewport(viewport)
              ? undefined
              : m.web_routes_use_100_to_4096_pixels_per_dimension_for({}, { locale })
          }
          control={
            <Input
              disabled={disabled}
              value={viewport}
              onChange={event => update({ default_viewport: event.target.value })}
            />
          }
        />
      )}
      <SettingRow
        label={m.web_routes_page_zoom({}, { locale })}
        control={
          <NativeSelect
            disabled={disabled}
            value={zoom}
            onChange={event => update({ default_zoom: Number(event.target.value) })}
          >
            {!zoomSteps.some(step => step / 100 === zoom) && (
              <option value={zoom}>{Math.round(zoom * 100)}%</option>
            )}
            {zoomSteps.map(step => (
              <option key={step} value={step / 100}>
                {step}%
              </option>
            ))}
          </NativeSelect>
        }
      />
    </>
  );
}
