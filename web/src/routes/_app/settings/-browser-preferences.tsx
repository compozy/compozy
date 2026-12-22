import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_routes";
import {
  Input,
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectItem,
  Switch,
} from "@compozy/ui";
import { History, Monitor, SlidersHorizontal } from "@compozy/ui/icons";
import { SettingRow, SettingsGroup } from "@/systems/settings";
import { BrowserSettingLabel } from "./-browser-setting-label";
import { BrowserTimePreferences } from "./-browser-time-preferences";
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
const runtimes = (locale: Locale) =>
  new Map([
    ["auto", m.web_routes_auto({}, { locale })],
    ["headless", m.web_routes_streamed({}, { locale })],
  ]);
const searchEngines = ["DuckDuckGo", "Google", "Bing", "Brave", "Kagi", "Custom"];
const zoomSteps = [25, 33, 50, 67, 75, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300, 400, 500];

interface PreferenceProps {
  value: Preferences;
  saved?: Preferences;
  update: (patch: Partial<Preferences>) => void;
  disabled: boolean;
}

export function BrowserPreferences({ value, saved, update, disabled }: PreferenceProps) {
  const locale = useLocale();

  return (
    <>
      <BrowserTimePreferences value={value} saved={saved} update={update} disabled={disabled} />
      <SettingsGroup
        title={
          <BrowserSettingLabel icon={SlidersHorizontal}>
            {m.web_routes_general({}, { locale })}
          </BrowserSettingLabel>
        }
      >
        <SettingRow
          label={m.web_routes_search_engine({}, { locale })}
          control={
            <Select
              disabled={disabled}
              value={value.search_engine}
              onValueChange={next => next !== null && update({ search_engine: next })}
            >
              <SelectTrigger aria-label={m.web_routes_search_engine({}, { locale })}>
                <SelectValue>
                  {value.search_engine === "custom"
                    ? m.web_routes_custom({}, { locale })
                    : searchEngines.find(engine => engine.toLowerCase() === value.search_engine)}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {searchEngines.map(item => (
                  <SelectItem key={item} value={item.toLowerCase()}>
                    {item === "Custom" ? m.web_routes_custom({}, { locale }) : item}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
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
        <SettingRow
          label={m.web_routes_open_links_in({}, { locale })}
          control={
            <Select
              disabled={disabled}
              value={value.link_target}
              onValueChange={next => next !== null && update({ link_target: next })}
            >
              <SelectTrigger aria-label={m.web_routes_open_links_in({}, { locale })}>
                <SelectValue>
                  {value.link_target === "app"
                    ? m.web_routes_browser({}, { locale })
                    : m.web_routes_system_browser({}, { locale })}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="app">{m.web_routes_browser({}, { locale })}</SelectItem>
                <SelectItem value="system">
                  {m.web_routes_system_browser({}, { locale })}
                </SelectItem>
              </SelectContent>
            </Select>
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
      </SettingsGroup>
      <SettingsGroup
        title={
          <BrowserSettingLabel icon={Monitor}>
            {m.web_routes_new_tabs({}, { locale })}
          </BrowserSettingLabel>
        }
      >
        <SettingRow
          label={m.web_routes_runtime({}, { locale })}
          description={m.web_routes_auto_uses_the_browser_on_this_computer_when({}, { locale })}
          control={
            <Select
              disabled={disabled}
              value={value.default_runtime}
              onValueChange={next => next !== null && update({ default_runtime: next })}
            >
              <SelectTrigger aria-label={m.web_routes_runtime({}, { locale })}>
                <SelectValue>
                  {runtimes(locale).get(value.default_runtime) ??
                    m.web_routes_unavailable_runtime({}, { locale })}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {Array.from(runtimes(locale), ([id, label]) => (
                  <SelectItem key={id} value={id}>
                    {label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          }
        />
        <DisplayPreferences value={value} update={update} disabled={disabled} />
      </SettingsGroup>
    </>
  );
}

export function JournalPreferences({ value, update, disabled }: PreferenceProps) {
  const locale = useLocale();

  const remote = value.remote;
  return (
    <>
      <SettingsGroup
        title={
          <BrowserSettingLabel icon={History}>
            {m.web_routes_journal({}, { locale })}
          </BrowserSettingLabel>
        }
      >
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
            {m.web_routes_remote_computers_label({}, { locale })}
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
          <Select
            disabled={disabled}
            value={custom ? "custom" : viewport}
            onValueChange={next =>
              next !== null &&
              update({
                default_viewport: next === "custom" ? "1280x720" : next,
              })
            }
          >
            <SelectTrigger aria-label={m.web_routes_viewport({}, { locale })}>
              <SelectValue>
                {custom
                  ? m.web_routes_custom({}, { locale })
                  : viewport === "fill"
                    ? m.web_routes_fill({}, { locale })
                    : (presets[viewport.slice(7)] ?? m.web_routes_saved_preset({}, { locale }))}
              </SelectValue>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="fill">{m.web_routes_fill({}, { locale })}</SelectItem>
              {Object.entries(presets).map(([id, label]) => (
                <SelectItem key={id} value={"preset:" + id}>
                  {label}
                </SelectItem>
              ))}
              {viewport.startsWith("preset:") && !Object.hasOwn(presets, viewport.slice(7)) && (
                <SelectItem value={viewport}>
                  {m.web_routes_saved_preset({}, { locale })}
                </SelectItem>
              )}
              <SelectItem value="custom">{m.web_routes_custom({}, { locale })}</SelectItem>
            </SelectContent>
          </Select>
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
          <Select
            disabled={disabled}
            value={zoom}
            onValueChange={next => next !== null && update({ default_zoom: Number(next) })}
          >
            <SelectTrigger aria-label={m.web_routes_page_zoom({}, { locale })}>
              <SelectValue>{Math.round(zoom * 100)}%</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {!zoomSteps.some(step => step / 100 === zoom) && (
                <SelectItem value={zoom}>{Math.round(zoom * 100)}%</SelectItem>
              )}
              {zoomSteps.map(step => (
                <SelectItem key={step} value={step / 100}>
                  {step}%
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        }
      />
    </>
  );
}
