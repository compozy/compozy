import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle } from "@compozy/ui/icons";

export function SettingsRuntimeUnavailable({
  slug,
  description: providedDescription,
}: {
  slug: string;
  description?: string;
}) {
  const locale = useLocale();
  const description =
    providedDescription === undefined
      ? m.settings_forms_live_runtime_data_is_unavailable_saved_configuration_remains(
          {},
          { locale }
        )
      : providedDescription;

  return (
    <div
      className="flex items-start gap-2.5 rounded-md bg-warning-tint px-3.5 py-3 text-form-label leading-normal text-muted-foreground"
      data-testid={`settings-page-${slug}-runtime-unavailable`}
      role="status"
    >
      <AlertTriangle aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-warning" />
      <div className="min-w-0">
        <span className="block text-body font-medium text-fg">
          {m.settings_forms_runtime_data_unavailable({}, { locale })}
        </span>
        {description}
      </div>
    </div>
  );
}
