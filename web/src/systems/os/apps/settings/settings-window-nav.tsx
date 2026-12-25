import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { useState, type ComponentProps, type MouseEvent, type Ref } from "react";

import { cn, ConnectionIndicator, SearchInput, type ConnectionStatus } from "@compozy/ui";

import type { OsWindowRoute } from "../../lib/os-types";
import { settingsConnectionLabel } from "./settings-connection-label";
import { SETTINGS_NAV_ITEM_CLASS, settingsNavItemTone } from "./settings-nav-classes";
import {
  SettingsNavFrame,
  SettingsNavGroup,
  SettingsNavItemContent,
  type SettingsNavBadge,
} from "./settings-nav-parts";
// Leaf modules, not the `@/systems/settings` barrel: it re-exports daemon-bound
// hooks, and this nav renders in prototypes from fixtures.
import {
  filterSettingsSections,
  getSettingsSectionGroups,
  settingsSectionPath,
} from "@/systems/settings/lib/sections";
import type { SettingsSectionDescriptor, SettingsSectionSlug } from "@/systems/settings/types";

export interface SettingsWindowNavProps extends Omit<ComponentProps<"nav">, "children" | "ref"> {
  activeSlug: string;
  connection: ConnectionStatus;
  /** Optional count badges per section slug (e.g. warning count for new sign-ins on Account). */
  badges?: Partial<Record<SettingsSectionSlug, SettingsNavBadge>>;
  /**
   * Receives a plain click on a section link. Section links are window
   * navigation, not page navigation: the shell writes the URL and steers the
   * window, which a router `<Link>` cannot do when the location already reads
   * the chosen section. Modified clicks keep native link behavior.
   */
  onNavigate: (route: OsWindowRoute) => void;
  /** Warms a section's code on link hover/focus so switching has no loading frame. */
  onPreload?: (slug: string) => void;
  searchInputRef?: Ref<HTMLInputElement>;
}

/** Window-owned Settings navigation for compact and desktop layouts. */
export function SettingsWindowNav({
  activeSlug,
  connection,
  badges,
  onNavigate,
  onPreload,
  searchInputRef,
  className,
  ...navProps
}: SettingsWindowNavProps) {
  const locale = useLocale();
  const [query, setQuery] = useState("");
  const visible = filterSettingsSections(query, locale);

  return (
    <SettingsNavFrame
      activeSlug={activeSlug}
      className={className}
      footer={
        <ConnectionIndicator
          label={settingsConnectionLabel(connection, locale)}
          status={connection}
        />
      }
      search={
        <SearchInput
          aria-label={m.shell_apps_search_settings({}, { locale })}
          autoComplete="off"
          containerClassName="mt-2.5 w-full min-w-0 bg-canvas"
          data-testid="settings-nav-search"
          kbd="/"
          onChange={setQuery}
          placeholder={m.shell_apps_search_settings({}, { locale })}
          ref={searchInputRef}
          value={query}
        />
      }
      {...navProps}
    >
      {getSettingsSectionGroups(locale).map(group => {
        const sections = visible.filter(section => section.group === group.id);
        if (sections.length === 0) return null;
        return (
          <SettingsNavGroup key={group.id} label={group.label}>
            {sections.map(section => (
              <SettingsSectionLink
                badge={badges?.[section.slug]}
                isActive={section.slug === activeSlug}
                key={section.slug}
                onNavigate={onNavigate}
                onPreload={onPreload}
                section={section}
              />
            ))}
          </SettingsNavGroup>
        );
      })}
      {visible.length === 0 ? (
        <p
          className="hidden px-2 py-3 text-form-label text-subtle @min-settings-takeover:block"
          data-testid="settings-nav-empty"
        >
          {m.shell_apps_no_settings_match({ query: query.trim() }, { locale })}
        </p>
      ) : null}
    </SettingsNavFrame>
  );
}

interface SettingsSectionLinkProps extends Omit<ComponentProps<typeof Link>, "children" | "to"> {
  section: SettingsSectionDescriptor;
  isActive: boolean;
  badge?: SettingsNavBadge;
  onNavigate: (route: OsWindowRoute) => void;
  onPreload?: (slug: string) => void;
}

function isPlainLeftClick(event: MouseEvent<HTMLAnchorElement>): boolean {
  return event.button === 0 && !event.metaKey && !event.altKey && !event.ctrlKey && !event.shiftKey;
}

function SettingsSectionLink({
  section,
  isActive,
  badge,
  onNavigate,
  onPreload,
  className,
  onClick,
  onFocus,
  onPointerEnter,
  ...linkProps
}: SettingsSectionLinkProps) {
  const handleClick = (event: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(event);
    if (event.defaultPrevented || !isPlainLeftClick(event)) return;
    event.preventDefault();
    onNavigate({ pathname: settingsSectionPath(section.slug), search: {} });
  };

  return (
    <Link
      {...linkProps}
      onClick={handleClick}
      onFocus={event => {
        onFocus?.(event);
        onPreload?.(section.slug);
      }}
      onPointerEnter={event => {
        onPointerEnter?.(event);
        onPreload?.(section.slug);
      }}
      aria-current={isActive ? "page" : undefined}
      className={cn(
        SETTINGS_NAV_ITEM_CLASS,
        "transition-colors duration-base focus-visible:outline-none focus-visible:shadow-focus-ring",
        settingsNavItemTone(isActive),
        !isActive && "hover:bg-surface-2 hover:text-fg",
        className
      )}
      data-active={isActive ? "true" : "false"}
      data-testid={`settings-section-${section.slug}`}
      to={settingsSectionPath(section.slug)}
    >
      <SettingsNavItemContent badge={badge} isActive={isActive} section={section} />
    </Link>
  );
}
