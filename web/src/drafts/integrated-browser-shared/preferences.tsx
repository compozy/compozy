import { useState } from "react";
import { Input, NativeSelect, Switch } from "@compozy/ui";
import { Monitor, SlidersHorizontal } from "@compozy/ui/icons";
import { zoomSteps } from "@/systems/browser/mocks/browser-fixtures";
import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";
import { presets } from "./presets";
import { BrowserSettingLabel } from "./settings-label";

const limits = [
  { name: "Frame rate", unit: "fps", min: 1, max: 30, value: 15 },
  { name: "JPEG quality", unit: "%", min: 10, max: 90, value: 60 },
  { name: "Maximum width", unit: "px", min: 320, max: 2560, value: 1440 },
];

export function BrowserPreferences({ viewer }: { viewer: boolean }) {
  const [search, setSearch] = useState("DuckDuckGo");
  const [custom, setCustom] = useState("");
  const [viewport, setViewport] = useState("Fill");
  const [remote, setRemote] = useState(true);
  return (
    <>
      <SettingsGroup
        title={<BrowserSettingLabel icon={SlidersHorizontal}>Defaults</BrowserSettingLabel>}
      >
        <SettingRow
          label="Runtime"
          description="Auto uses the desktop browser when available."
          control={
            <NativeSelect disabled={viewer} defaultValue="Auto">
              <option>Auto</option>
              <option>Headless</option>
            </NativeSelect>
          }
        />
        <SettingRow
          label="Open links in"
          control={
            <NativeSelect disabled={viewer}>
              <option>Browser app</option>
              <option>System browser</option>
            </NativeSelect>
          }
        />
        <SettingRow
          label="Open terminal links in Browser"
          description="Set $BROWSER in new terminal sessions."
          control={<Switch disabled={viewer} />}
        />
        <SettingRow
          label="Search engine"
          control={
            <NativeSelect
              disabled={viewer}
              value={search}
              onChange={event => setSearch(event.target.value)}
            >
              {["DuckDuckGo", "Google", "Bing", "Brave", "Kagi", "Custom"].map(item => (
                <option key={item}>{item}</option>
              ))}
            </NativeSelect>
          }
        />
        {search === "Custom" && (
          <SettingRow
            label="Search URL"
            error={!custom.includes("%s") ? "Include %s for the query." : undefined}
            control={
              <Input
                disabled={viewer}
                value={custom}
                onChange={event => setCustom(event.target.value)}
                placeholder="https://search.example/?q=%s"
              />
            }
          />
        )}
        <SettingRow
          label="Viewport"
          control={
            <NativeSelect
              disabled={viewer}
              value={viewport}
              onChange={event => setViewport(event.target.value)}
            >
              <option>Fill</option>
              {Object.values(presets).flatMap(group =>
                Object.keys(group).map(item => <option key={item}>{item}</option>)
              )}
              <option>Custom</option>
            </NativeSelect>
          }
        />
        {viewport === "Custom" && (
          <SettingRow
            label="Width × height"
            control={<Input disabled={viewer} defaultValue="1280x720" />}
          />
        )}
        <SettingRow
          label="Page zoom"
          control={
            <NativeSelect disabled={viewer} defaultValue="100%">
              {zoomSteps.map(step => (
                <option key={step}>{step}%</option>
              ))}
            </NativeSelect>
          }
        />
        <SettingRow
          label="Appearance"
          control={
            <NativeSelect disabled={viewer}>
              <option>System</option>
              <option>Light</option>
              <option>Dark</option>
            </NativeSelect>
          }
        />
        <SettingRow
          label="Keep journal entries"
          description="Days before Browser deletes old entries."
          control={
            <Input disabled={viewer} type="number" className="w-24" min={1} defaultValue={30} />
          }
        />
      </SettingsGroup>
      <SettingsGroup
        title={<BrowserSettingLabel icon={Monitor}>Remote Computers</BrowserSettingLabel>}
        description="These limits apply to all workspaces on this computer."
      >
        <SettingRow
          label="Stream remote tabs"
          control={<Switch disabled={viewer} checked={remote} onCheckedChange={setRemote} />}
        />
        {limits.map(({ name, unit, min, max, value }) => (
          <SettingRow
            key={name}
            label={name}
            description={min + "–" + max + " " + unit}
            control={
              <Input
                type="number"
                className="w-24"
                disabled={viewer || !remote}
                min={min}
                max={max}
                defaultValue={value}
              />
            }
          />
        ))}
      </SettingsGroup>
    </>
  );
}
