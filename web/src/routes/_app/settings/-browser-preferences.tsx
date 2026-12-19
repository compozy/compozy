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
  const remote = value.remote;
  return (
    <>
      <SettingsGroup
        title={<BrowserSettingLabel icon={SlidersHorizontal}>Defaults</BrowserSettingLabel>}
      >
        <SettingRow
          label="Runtime"
          description="Auto uses the desktop browser when available."
          control={
            <NativeSelect
              disabled={disabled}
              value={value.default_runtime}
              onChange={event => update({ default_runtime: event.target.value })}
            >
              <option value="auto">Auto</option>
              <option value="headless">Headless</option>
            </NativeSelect>
          }
        />
        <SettingRow
          label="Open links in"
          control={
            <NativeSelect
              disabled={disabled}
              value={value.link_target}
              onChange={event => update({ link_target: event.target.value })}
            >
              <option value="app">Browser app</option>
              <option value="system">System browser</option>
            </NativeSelect>
          }
        />
        <SettingRow
          label="Open terminal links in Browser"
          description="Set $BROWSER in new terminal sessions."
          control={
            <Switch
              disabled={disabled}
              checked={value.terminal_open}
              onCheckedChange={terminal_open => update({ terminal_open })}
            />
          }
        />
        <SettingRow
          label="Enable cookie import"
          control={
            <Switch
              disabled={disabled}
              checked={value.cookie_import_enabled}
              onCheckedChange={cookie_import_enabled => update({ cookie_import_enabled })}
            />
          }
        />
        <SettingRow
          label="Search engine"
          control={
            <NativeSelect
              disabled={disabled}
              value={value.search_engine}
              onChange={event => update({ search_engine: event.target.value })}
            >
              {searchEngines.map(item => (
                <option key={item} value={item.toLowerCase()}>
                  {item}
                </option>
              ))}
            </NativeSelect>
          }
        />
        {value.search_engine === "custom" && (
          <SettingRow
            label="Search URL"
            error={
              !validSearch(value.custom_search_url ?? "")
                ? "Enter an HTTP or HTTPS URL with %s for the query."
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
          label="Keep journal entries"
          description="Days before Browser deletes old entries."
          error={
            !inRange(value.journal_retention_days, 1)
              ? "Enter a positive number of days."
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
        title={<BrowserSettingLabel icon={Monitor}>Remote Computers</BrowserSettingLabel>}
        description="These limits apply to all workspaces on this computer."
      >
        <SettingRow
          label="Stream remote tabs"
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
            label={name}
            description={min + "–" + max + " " + unit}
            error={
              !inRange(remote[key], min, max) ? "Enter a whole number in this range." : undefined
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
  const viewport = value.default_viewport;
  const custom = viewport !== "fill" && !viewport.startsWith("preset:");
  const zoom = value.default_zoom;
  return (
    <>
      <SettingRow
        label="Viewport"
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
            <option value="fill">Fill</option>
            {Object.entries(presets).map(([id, label]) => (
              <option key={id} value={"preset:" + id}>
                {label}
              </option>
            ))}
            {viewport.startsWith("preset:") && !Object.hasOwn(presets, viewport.slice(7)) && (
              <option value={viewport}>{viewport}</option>
            )}
            <option value="custom">Custom</option>
          </NativeSelect>
        }
      />
      {custom && (
        <SettingRow
          label="Width × height"
          error={
            validViewport(viewport)
              ? undefined
              : "Use 100 to 4096 pixels per dimension, for example 1280x720."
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
        label="Page zoom"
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
