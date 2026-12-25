import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps, ReactNode } from "react";

import { cn, Pill } from "@compozy/ui";

import type { SettingsSectionDescriptor } from "@/systems/settings";

import { useOpenSectionInView } from "./use-open-section-in-view";

export interface SettingsNavBadge {
  count: number;
  tone?: "warning" | "neutral";
}

// The frame of the Settings navigation, shared by the live nav and by the window's loading
// fallback so the two hold the same geometry: a horizontal strip in a narrow window and a
// `w-settings-nav` rail once the window passes the takeover width.

export interface SettingsNavFrameProps extends Omit<ComponentProps<"nav">, "children" | "ref"> {
  /** The open section. Its item, marked with `data-active`, stays in view when it changes. */
  activeSlug: string;
  /** The search field; it only shows in the rail, where it stays above the scrolled list. */
  search: ReactNode;
  /** The daemon status line at the foot of the rail. */
  footer: ReactNode;
  /** The section groups. */
  children: ReactNode;
}

export function SettingsNavFrame({
  activeSlug,
  search,
  footer,
  children,
  className,
  ...navProps
}: SettingsNavFrameProps) {
  const locale = useLocale();
  const nav = useOpenSectionInView(activeSlug);
  return (
    <nav
      aria-label={m.shell_apps_settings_navigation({}, { locale })}
      className={cn(
        "isolate flex w-full shrink-0 scroll-px-2 flex-row items-center gap-1 overflow-x-auto border-b border-line-soft bg-sunken px-2 py-1.5",
        // The top padding of the scroll clears the search field that stays in place.
        "@min-settings-takeover:scroll-pt-11 @min-settings-takeover:scroll-pb-2",
        "@min-settings-takeover:w-settings-nav @min-settings-takeover:flex-col @min-settings-takeover:items-stretch @min-settings-takeover:gap-0 @min-settings-takeover:overflow-y-auto @min-settings-takeover:border-r @min-settings-takeover:border-b-0 @min-settings-takeover:px-2.5 @min-settings-takeover:py-0",
        className
      )}
      data-testid="settings-section-nav"
      {...navProps}
      ref={nav}
    >
      <div className="z-1 hidden bg-sunken @min-settings-takeover:sticky @min-settings-takeover:top-0 @min-settings-takeover:-mb-1.5 @min-settings-takeover:block @min-settings-takeover:pb-1.5">
        {search}
      </div>

      <div className="flex flex-row items-center gap-1 @min-settings-takeover:flex-1 @min-settings-takeover:flex-col @min-settings-takeover:items-stretch @min-settings-takeover:gap-0 @min-settings-takeover:pb-2">
        {children}
      </div>

      <div
        className="hidden items-center gap-2 border-t border-line-soft px-2 py-2.5 @min-settings-takeover:flex"
        data-testid="settings-daemon-status"
      >
        {footer}
      </div>
    </nav>
  );
}

/** One group of sections under its eyebrow, which only shows in the rail. */
export function SettingsNavGroup({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <div className="flex flex-row items-center gap-1 @min-settings-takeover:flex-col @min-settings-takeover:items-stretch @min-settings-takeover:gap-0">
      <span className="eyebrow hidden px-2 pt-3 pb-1 text-faint @min-settings-takeover:block">
        {label}
      </span>
      {children}
    </div>
  );
}

/** A section's glyph, name, and optional count badge. */
export function SettingsNavItemContent({
  section,
  isActive,
  badge,
}: {
  section: Pick<SettingsSectionDescriptor, "icon" | "label"> & { slug?: string };
  isActive: boolean;
  badge?: SettingsNavBadge;
}) {
  const Icon = section.icon;
  return (
    <>
      <Icon
        aria-hidden="true"
        className={cn("size-4 shrink-0", isActive ? "text-fg" : "text-subtle")}
      />
      <span className="whitespace-nowrap @min-settings-takeover:truncate" title={section.label}>
        {section.label}
      </span>
      {badge && badge.count > 0 ? (
        <Pill
          className="ms-auto shrink-0"
          data-testid={section.slug ? `settings-section-badge-${section.slug}` : undefined}
          size="xs"
          tone={badge.tone ?? "warning"}
        >
          {badge.count}
        </Pill>
      ) : null}
    </>
  );
}
