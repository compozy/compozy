import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Settings, Timer } from "@compozy/ui/icons";
import { useState } from "react";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@compozy/ui";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";
import { SettingsPageFrame } from "@/systems/settings/components/settings-page-frame";
import { PROJECT, SESSION } from "../browser-ux-shared/model";
import { Shell } from "../browser-ux-shared/shell";
import { BrowserPreferences } from "../integrated-browser-shared/preferences";
import { SettingsNavigation } from "../integrated-browser-shared/settings";
import { BrowserSettingLabel } from "../integrated-browser-shared/settings-label";

export const meta = definePrototype({
  title: "Browser settings",
  spec: "browser-ux",
  surface: "S12",
  route: "/settings/browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "default", label: "Default times" },
    { id: "invalid", label: "A time is out of range" },
  ],
});

const TIMES = [
  {
    id: "idle",
    label: "Unused tabs sleep after",
    description: "A sleeping tab stays in its place and loads again when you select it.",
    unit: "min",
    min: 1,
    max: 1440,
    value: "30",
  },
  {
    id: "finished",
    label: "Finished agents' tabs sleep after",
    description: "0 puts them to sleep at once.",
    unit: "min",
    min: 0,
    max: 1440,
    value: "2",
  },
  {
    id: "control",
    label: "Your control ends after",
    description:
      "The agent can continue after this time without your input. Never during a sign-in.",
    unit: "s",
    min: 5,
    max: 3600,
    value: "30",
  },
] as const;

function TimeRow({
  time,
  initial,
  disabled,
}: {
  time: (typeof TIMES)[number];
  initial: string;
  disabled: boolean;
}) {
  const [value, setValue] = useState(initial);
  const number = Number(value);
  const valid = value.trim() !== "" && number >= time.min && number <= time.max;
  return (
    <SettingRow
      label={time.label}
      description={time.description}
      error={
        valid
          ? undefined
          : `Enter a value from ${time.min} to ${time.max.toLocaleString("en-US")} ${time.unit}.`
      }
      control={
        <InputGroup className="w-28">
          <InputGroupInput
            type="number"
            inputMode="numeric"
            aria-label={time.label}
            aria-invalid={!valid}
            min={time.min}
            max={time.max}
            value={value}
            disabled={disabled}
            onChange={event => setValue(event.target.value)}
          />
          <InputGroupAddon align="inline-end">{time.unit}</InputGroupAddon>
        </InputGroup>
      }
    />
  );
}

export default function Prototype({ state, role }: PrototypeProps) {
  const viewer = role === "viewer";
  return (
    <Shell
      app="settings"
      activeTabId="settings"
      pageCount={7}
      tabs={[
        {
          id: "session",
          windows: [{ id: "win-session", app: "session", title: SESSION, provider: "claude" }],
        },
        { id: "settings", windows: [{ id: "win-settings", app: "settings", title: "Settings" }] },
      ]}
    >
      <OsWindowSurface
        glyph={<Settings className="size-4" />}
        title="Settings · Browser"
        onClose={() => undefined}
      >
        <div className="@container flex min-h-0 flex-1">
          <div className="flex min-h-0 w-full flex-col @min-settings-takeover:flex-row">
            <SettingsNavigation />
            <SettingsPageFrame
              slug="browser"
              description={
                viewer
                  ? "Only operators can change browser settings."
                  : `Browser settings for ${PROJECT}.`
              }
            >
              <SettingsGroup
                key={state}
                title={<BrowserSettingLabel icon={Timer}>Sleep and control</BrowserSettingLabel>}
              >
                {TIMES.map(time => (
                  <TimeRow
                    key={time.id}
                    time={time}
                    initial={state === "invalid" && time.id === "control" ? "2" : time.value}
                    disabled={viewer}
                  />
                ))}
              </SettingsGroup>
              <BrowserPreferences viewer={viewer} />
            </SettingsPageFrame>
          </div>
        </div>
      </OsWindowSurface>
    </Shell>
  );
}
