import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { ReactNode } from "react";

import { cn, HelpTip } from "@compozy/ui";

export interface SettingsGroupProps {
  title?: ReactNode;
  /**
   * Explanation for the group, rendered as a `HelpTip` beside the title.
   * Use `description` only for runtime consequences.
   */
  help?: ReactNode;
  /** Visible line under the title. Reserved for runtime consequences. */
  description?: ReactNode;
  /** Optional header action (quiet, right-aligned). */
  action?: ReactNode;
  /** Rendered inside the panelbox frame; usually `SettingRow`s. */
  children: ReactNode;
  /** Drop the panelbox frame (tiles and choice grids frame themselves). */
  bare?: boolean;
  className?: string;
  "data-testid"?: string;
}

/**
 * A titled cluster of setting rows (design system §04): sentence-case title,
 * optional HelpTip, consequence line only when the runtime will do something,
 * rows inside one panelbox.
 */
export function SettingsGroup({
  title,
  help,
  description,
  action,
  children,
  bare = false,
  className,
  "data-testid": testId,
}: SettingsGroupProps) {
  return (
    <section className={cn("flex min-w-0 flex-col gap-2.5", className)} data-testid={testId}>
      <SettingsGroupHeader action={action} description={description} help={help} title={title} />
      {bare ? (
        children
      ) : (
        <div className="overflow-hidden rounded-lg bg-card shadow-card">{children}</div>
      )}
    </section>
  );
}

function SettingsGroupTitle({ title, help }: Pick<SettingsGroupProps, "title" | "help">) {
  const locale = useLocale();

  if (!title && !help) return null;
  return (
    <div className="flex min-w-0 items-center gap-1.5">
      {title ? (
        <h2 className="min-w-0 text-item-title font-medium tracking-tight wrap-anywhere text-fg-strong">
          {title}
        </h2>
      ) : null}
      {help ? <HelpTip label={groupHelpLabel(title, locale)}>{help}</HelpTip> : null}
    </div>
  );
}

function SettingsGroupHeader({
  title,
  help,
  description,
  action,
}: Pick<SettingsGroupProps, "title" | "help" | "description" | "action">) {
  if (!title && !help && !description && !action) return null;
  return (
    <header className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
      <div className="flex min-w-[min(100%,--spacing(40))] flex-1 flex-col gap-1">
        <SettingsGroupTitle help={help} title={title} />
        {description ? (
          <p className="max-w-settings-page-description text-form-label leading-normal wrap-anywhere text-pretty text-muted-foreground">
            <bdi>{description}</bdi>
          </p>
        ) : null}
      </div>
      {action ? (
        <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">{action}</div>
      ) : null}
    </header>
  );
}

function groupHelpLabel(title: ReactNode, locale: Locale = getLocale()) {
  return typeof title === "string"
    ? m.settings_forms_about_value({ value: String(title.toLowerCase()) }, { locale })
    : m.settings_forms_more_information({}, { locale });
}
