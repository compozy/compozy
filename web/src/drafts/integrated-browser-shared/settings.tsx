import { useState } from "react";
import { Button, Pill, SearchInput, Spinner, cn } from "@compozy/ui";
import {
  AppWindow,
  CircleCheck,
  Cpu,
  Download,
  FolderOpen,
  History,
  RefreshCw,
  Settings,
  TriangleAlert,
} from "@compozy/ui/icons";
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
import { BrowserSettingLabel } from "./settings-label";

const sections = SETTINGS_SECTIONS;

export function SettingsNavigation() {
  const [query, setQuery] = useState("");
  const filtered = sections.filter(item =>
    (item.label + " " + item.keywords).toLowerCase().includes(query.toLowerCase())
  );
  return (
    <SettingsNavFrame
      activeSlug="browser"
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
                  data-active={item.slug === "browser" ? "true" : undefined}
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

function EngineStatus({ status }: { status: string }) {
  const setup = status === "setup";
  const installing = status === "installing";
  return (
    <Pill size="xs" tone={setup ? "warning" : "neutral"}>
      {setup ? (
        <TriangleAlert aria-hidden className="size-3" />
      ) : installing ? (
        <Spinner className="size-3" />
      ) : (
        <CircleCheck aria-hidden className="size-3" />
      )}
      {setup ? "Setup required" : installing ? "Installing" : "Installed"}
    </Pill>
  );
}

function Engine({ state, viewer }: Scene) {
  const [override, setStatus] = useState<string>();
  const status = override ?? state;
  const setup = status === "setup";
  const installing = status === "installing";
  return (
    <SettingsGroup
      title={<BrowserSettingLabel icon={Cpu}>Engine</BrowserSettingLabel>}
      action={<EngineStatus status={status} />}
    >
      <SettingRow
        label={<BrowserSettingLabel icon={AppWindow}>Chromium</BrowserSettingLabel>}
        description={"Pinned version " + engine}
        control={
          !viewer && (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => setStatus(installing ? "healthy" : "installing")}
            >
              {setup ? <Download /> : <RefreshCw />}
              {setup ? "Install" : installing ? "Check status" : "Re-verify"}
            </Button>
          )
        }
      />
      {(installing || setup) && (
        <div className="px-4 pb-3">
          {installing ? (
            <EngineProgress bytes_downloaded={67108864} bytes_total={104857600} />
          ) : (
            <HostSetup command="compozy browser setup" cause="AppArmor blocks user namespaces." />
          )}
        </div>
      )}
      <SettingRow
        label={<BrowserSettingLabel icon={FolderOpen}>Executable path</BrowserSettingLabel>}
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
            <SettingsNavigation />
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
                <History />
                Open Browser Journal
              </Button>
            </SettingsPageFrame>
          </div>
        </div>
      </OsWindowSurface>
    </Desk>
  );
}
