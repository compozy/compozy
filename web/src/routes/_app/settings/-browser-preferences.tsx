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
const runtimes = new Map([
  ["auto", "Auto"],
  ["headless", "Streamed"],
]);
const searchEngines = ["DuckDuckGo", "Google", "Bing", "Brave", "Kagi", "Custom"];
const zoomSteps = [25, 33, 50, 67, 75, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300, 400, 500];

interface PreferenceProps {
  value: Preferences;
  update: (patch: Partial<Preferences>) => void;
  disabled: boolean;
}

export function BrowserPreferences({ value, update, disabled }: PreferenceProps) {
  return (
    <>
      <SettingsGroup
        title={<BrowserSettingLabel icon={SlidersHorizontal}>General</BrowserSettingLabel>}
      >
        <SettingRow
          label="Search engine"
          control={
            <Select
              disabled={disabled}
              value={value.search_engine}
              onValueChange={next => next !== null && update({ search_engine: next })}
            >
              <SelectTrigger aria-label="Search engine">
                <SelectValue>
                  {searchEngines.find(engine => engine.toLowerCase() === value.search_engine)}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {searchEngines.map(item => (
                  <SelectItem key={item} value={item.toLowerCase()}>
                    {item}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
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
        <SettingRow
          label="Open links in"
          control={
            <Select
              disabled={disabled}
              value={value.link_target}
              onValueChange={next => next !== null && update({ link_target: next })}
            >
              <SelectTrigger aria-label="Open links in">
                <SelectValue>
                  {value.link_target === "app" ? "Browser" : "System browser"}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="app">Browser</SelectItem>
                <SelectItem value="system">System browser</SelectItem>
              </SelectContent>
            </Select>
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
      </SettingsGroup>
      <SettingsGroup title={<BrowserSettingLabel icon={Monitor}>New tabs</BrowserSettingLabel>}>
        <SettingRow
          label="Runtime"
          description="Auto uses the browser on this computer when available."
          control={
            <Select
              disabled={disabled}
              value={value.default_runtime}
              onValueChange={next => next !== null && update({ default_runtime: next })}
            >
              <SelectTrigger aria-label="Runtime">
                <SelectValue>
                  {runtimes.get(value.default_runtime) ?? "Unavailable runtime"}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {Array.from(runtimes, ([id, label]) => (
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
  const remote = value.remote;
  return (
    <>
      <SettingsGroup title={<BrowserSettingLabel icon={History}>Journal</BrowserSettingLabel>}>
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
        title={<BrowserSettingLabel icon={Monitor}>Remote computers</BrowserSettingLabel>}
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
            <SelectTrigger aria-label="Viewport">
              <SelectValue>
                {custom
                  ? "Custom"
                  : viewport === "fill"
                    ? "Fill"
                    : (presets[viewport.slice(7)] ?? "Saved preset")}
              </SelectValue>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="fill">Fill</SelectItem>
              {Object.entries(presets).map(([id, label]) => (
                <SelectItem key={id} value={"preset:" + id}>
                  {label}
                </SelectItem>
              ))}
              {viewport.startsWith("preset:") && !Object.hasOwn(presets, viewport.slice(7)) && (
                <SelectItem value={viewport}>Saved preset</SelectItem>
              )}
              <SelectItem value="custom">Custom</SelectItem>
            </SelectContent>
          </Select>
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
          <Select
            disabled={disabled}
            value={zoom}
            onValueChange={next => next !== null && update({ default_zoom: Number(next) })}
          >
            <SelectTrigger aria-label="Page zoom">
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
