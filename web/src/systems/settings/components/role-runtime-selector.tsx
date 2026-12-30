import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import type { RoleRuntimeValue } from "../lib/roles-config";
import type { RolesRuntimeOptions } from "../hooks/use-roles-runtime-options";
import { RuntimeSelector, type RuntimeSelectorValue } from "@/systems/runtime";

export interface RoleRuntimeSelectorProps {
  value: RoleRuntimeValue;
  options: RolesRuntimeOptions;
  backgroundRole?: boolean;
  disabled?: boolean;
  triggerId?: string;
  triggerTestId: string;
  ariaLabelledby?: string;
  onChange: (next: RoleRuntimeValue) => void;
}

/**
 * The role routing control: one runtime selector standing in for provider,
 * model and reasoning effort. Empty strings mean "inherit", exactly as the
 * `[roles]` section stores them.
 */
export function RoleRuntimeSelector({
  value,
  options,
  backgroundRole,
  disabled,
  triggerId,
  triggerTestId,
  ariaLabelledby,
  onChange,
}: RoleRuntimeSelectorProps) {
  const locale = useLocale();

  const selectorValue: RuntimeSelectorValue = {
    provider: value.provider,
    model: value.model,
    reasoning_effort: value.reasoning_effort as RuntimeSelectorValue["reasoning_effort"],
    ...(value.acp_options ? { acp_options: value.acp_options } : {}),
  };
  return (
    <RuntimeSelector
      variant="small"
      value={selectorValue}
      providers={options.providers}
      models={options.models}
      loading={options.loading}
      refreshing={options.refreshing}
      onRefreshCatalog={options.refresh}
      disabled={disabled}
      speed={backgroundRole ? undefined : value.speed || "normal"}
      onSpeedChange={backgroundRole ? undefined : speed => onChange({ ...value, speed })}
      modelPlaceholder={
        backgroundRole
          ? m.settings_providers_automatic({}, { locale })
          : m.settings_providers_inherit({}, { locale })
      }
      triggerId={triggerId}
      triggerTestId={triggerTestId}
      {...(ariaLabelledby ? { ariaLabelledby } : {})}
      {...(options.catalogError ? { catalogStatus: options.catalogError } : {})}
      onChange={(next, normalizedSpeed) =>
        onChange({
          provider: next.provider,
          model: next.model,
          reasoning_effort: next.reasoning_effort,
          speed: normalizedSpeed ?? value.speed,
          acp_options: next.acp_options,
        })
      }
    />
  );
}
