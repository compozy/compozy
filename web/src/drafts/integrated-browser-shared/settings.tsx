import { useState } from "react";
import { Button, Pill, SearchInput, cn } from "@compozy/ui";
import { Globe, Settings } from "@compozy/ui/icons";
import { EngineProgress, HostSetup } from "@/systems/browser/components/engine-status";
import { engine, workspace } from "@/systems/browser/mocks/browser-fixtures";
import {
  SETTINGS_NAV_ITEM_CLASS,
  settingsNavItemTone,
} from "@/systems/os/apps/settings/settings-nav-classes";
import {
  SettingsNavFrame,
  SettingsNavGroup,
  SettingsNavItemContent,
} from "@/systems/os/apps/settings/settings-nav-parts";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";
import { SettingsPageFrame } from "@/systems/settings/components/settings-page-frame";
import { SETTINGS_SECTIONS, SETTINGS_SECTION_GROUPS } from "@/systems/settings/lib/sections";
import { Desk } from "./desk";
import { visit, type Scene } from "./navigation";
import { BrowserPreferences } from "./preferences";
import { OriginPolicies, Profiles } from "./profiles";

const sections = [
  ...SETTINGS_SECTIONS.slice(0, 2),
  {
    slug: "browser",
    label: "Browser",
    group: "workspace",
    icon: Globe,
    keywords: "engine chromium profiles cookies vault origins journal search remote",
  },
  ...SETTINGS_SECTIONS.slice(2),
];

function Navigation() {
  const [query, setQuery] = useState("");
  const filtered = sections.filter(item =>
    (item.label + " " + item.keywords).toLowerCase().includes(query.toLowerCase())
  );
  return (
    <SettingsNavFrame
      search={
        <div className="pt-3">
          <SearchInput
            aria-label="Search settings"
            placeholder="Search settings"
            value={query}
            onChange={setQuery}
          />
        </div>
      }
      footer={
        <Pill tone="neutral" size="xs">
          Connected
        </Pill>
      }
    >
      {SETTINGS_SECTION_GROUPS.map(group => {
        const items = filtered.filter(item => item.group === group.id);
        return (
          !!items.length && (
            <SettingsNavGroup key={group.id} label={group.label}>
              {items.map(item => (
                <span
                  key={item.slug}
                  aria-current={item.slug === "browser" ? "page" : undefined}
                  className={cn(
                    SETTINGS_NAV_ITEM_CLASS,
                    settingsNavItemTone(item.slug === "browser")
                  )}
                >
                  <SettingsNavItemContent section={item} isActive={item.slug === "browser"} />
                </span>
              ))}
            </SettingsNavGroup>
          )
        );
      })}
      {!filtered.length && <p className="p-2 text-small-body text-subtle">No matching settings</p>}
    </SettingsNavFrame>
  );
}

function Engine({ state, viewer }: Scene) {
  const [override, setStatus] = useState<string>();
  const status = override ?? state;
  const setup = status === "setup";
  const installing = status === "installing";
  return (
    <SettingsGroup
      title="Engine"
      action={
        <Pill size="xs" tone={setup ? "warning" : "neutral"}>
          {setup ? "Setup required" : installing ? "Installing" : "Installed"}
        </Pill>
      }
    >
      <SettingRow
        label="Chromium"
        description={"Pinned version " + engine}
        control={
          !viewer && (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => setStatus(installing ? "healthy" : "installing")}
            >
              {setup ? "Install" : installing ? "Check status" : "Re-verify"}
            </Button>
          )
        }
      />
      {(installing || setup) && (
        <div className="px-4 pb-3">{installing ? <EngineProgress /> : <HostSetup />}</div>
      )}
      <SettingRow
        label="Executable path"
        description="The daemon controls this path for every workspace."
        control={
          <code className="text-meta">{setup ? "/usr/bin/chromium" : "Managed by CompozyOS"}</code>
        }
      />
    </SettingsGroup>
  );
}

export function BrowserSettings(props: Scene) {
  const { state, viewer } = props;
  const policy = state === "policy";
  return (
    <Desk active="settings">
      <OsWindowSurface
        glyph={<Settings className="size-4" />}
        title="Settings · Browser"
        onClose={() => visit("start")}
      >
        <div className="@container flex min-h-0 flex-1">
          <div className="flex min-h-0 w-full flex-col @min-settings-takeover:flex-row">
            <Navigation />
            <SettingsPageFrame
              slug="browser"
              description={
                viewer
                  ? "Only operators can change browser settings."
                  : "Browser settings for " + workspace + "."
              }
            >
              {policy && <OriginPolicies {...props} />}
              <Engine {...props} />
              <Profiles {...props} />
              {!policy && <OriginPolicies {...props} />}
              <BrowserPreferences viewer={viewer} />
              <Button className="self-start" variant="secondary" onClick={() => visit("journal")}>
                Open Browser Journal
              </Button>
            </SettingsPageFrame>
          </div>
        </div>
      </OsWindowSurface>
    </Desk>
  );
}
