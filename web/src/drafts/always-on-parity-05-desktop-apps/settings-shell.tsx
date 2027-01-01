/** The Settings window with its real navigation, and the new Desktop apps entry after Computers. */
import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { AppWindow, Settings } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { cn, ConnectionIndicator, SearchInput } from "@compozy/ui";

import { settingsConnectionLabel } from "@/systems/os/apps/settings/settings-connection-label";
import {
  SETTINGS_NAV_ITEM_CLASS,
  settingsNavItemTone,
} from "@/systems/os/apps/settings/settings-nav-classes";
import {
  SettingsNavFrame,
  SettingsNavGroup,
  SettingsNavItemContent,
} from "@/systems/os/apps/settings/settings-nav-parts";
import { SettingsPageFrame } from "@/systems/settings/components/settings-page-frame";
import { filterSettingsSections, getSettingsSectionGroups } from "@/systems/settings/lib/sections";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { PROJECT } from "../always-on-parity-shared/world";
import { DESKTOP_APPS_COPY } from "./copy";

const SLUG = "desktop-apps";

export function SettingsShell({ overlay, children }: { overlay: ReactNode; children: ReactNode }) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  const locale = useLocale();
  const [query, setQuery] = useState("");
  const entry = { slug: SLUG, label: t.title, icon: AppWindow, group: "system" };
  const visible = filterSettingsSections(query, locale).flatMap(section =>
    section.slug === "computers" ? [section, entry] : [section]
  );
  const sections =
    query.trim() === "" || visible.includes(entry)
      ? visible
      : t.title.toLowerCase().includes(query.trim().toLowerCase())
        ? [...visible, entry]
        : visible;

  return (
    <DraftShell
      app="settings"
      glyph={<Settings aria-hidden="true" />}
      notifications={0}
      overlay={overlay}
      scope={PROJECT}
      sessionBadge={0}
      title={m.settings_forms_settings({}, { locale })}
      topbar={{ crumb: t.title }}
    >
      <div className="@container flex min-h-0 flex-1 flex-col overflow-hidden">
        <div className="flex min-h-0 flex-1 flex-col @min-settings-takeover:flex-row">
          <SettingsNavFrame
            activeSlug={SLUG}
            footer={
              <ConnectionIndicator
                label={settingsConnectionLabel("connected", locale)}
                status="connected"
              />
            }
            search={
              <SearchInput
                aria-label={t.searchSettings}
                autoComplete="off"
                containerClassName="mt-2.5 w-full min-w-0 bg-canvas"
                kbd="/"
                onChange={setQuery}
                placeholder={t.searchSettings}
                value={query}
              />
            }
          >
            {getSettingsSectionGroups(locale).map(group => {
              const items = sections.filter(section => section.group === group.id);
              if (items.length === 0) return null;
              return (
                <SettingsNavGroup key={group.id} label={group.label}>
                  {items.map(section => {
                    const active = section.slug === SLUG;
                    return (
                      <button
                        aria-current={active ? "page" : undefined}
                        className={cn(
                          SETTINGS_NAV_ITEM_CLASS,
                          "cursor-pointer text-left transition-colors duration-base focus-visible:shadow-focus-ring focus-visible:outline-none",
                          settingsNavItemTone(active),
                          !active && "hover:bg-surface-2 hover:text-fg"
                        )}
                        data-active={active}
                        key={section.slug}
                        type="button"
                      >
                        <SettingsNavItemContent isActive={active} section={section} />
                      </button>
                    );
                  })}
                </SettingsNavGroup>
              );
            })}
            {sections.length === 0 ? (
              <p className="hidden px-2 py-3 text-form-label text-subtle @min-settings-takeover:block">
                {t.noSettings(query.trim())}
              </p>
            ) : null}
          </SettingsNavFrame>
          <SettingsPageFrame slug={SLUG}>{children}</SettingsPageFrame>
        </div>
      </div>
    </DraftShell>
  );
}
