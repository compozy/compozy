import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import type { RolesRuntimeOptions } from "../hooks/use-roles-runtime-options";
import type { RoleRuntimeValue } from "../lib/roles-config";
import type { RoleViewModel } from "../lib/roles-view-model";
import { RoleFallbackEditor } from "./role-fallback-editor";
import { SettingsAdvancedFold, SettingsProvChip } from "./settings-advanced-fold";

export interface RoleAdvancedDetailsProps {
  vm: RoleViewModel;
  options: RolesRuntimeOptions;
  errors: Record<string, string>;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  disabled?: boolean;
  testId: string;
  onAdd: () => void;
  onRemove: (index: number) => void;
  onUpdate: (index: number, value: RoleRuntimeValue) => void;
  registerFieldRef: (id: string) => (element: HTMLElement | null) => void;
}

/**
 * The operator layer for one role: the ordered fallback chain and the config
 * provenance the daemon returned. Rendered bare so it does not frame itself
 * inside the role panel that already frames the row.
 */
export function RoleAdvancedDetails({
  vm,
  options,
  errors,
  open,
  onOpenChange,
  disabled,
  testId,
  onAdd,
  onRemove,
  onUpdate,
  registerFieldRef,
}: RoleAdvancedDetailsProps) {
  const locale = useLocale();

  const { role, status } = vm;
  const provenanceKeys = Object.keys(status.provenance);

  return (
    <SettingsAdvancedFold
      bare
      open={open}
      onOpenChange={onOpenChange}
      label={
        role === "auto_title"
          ? m.settings_providers_advanced_fallback_routes({}, { locale })
          : m.settings_providers_config_provenance({}, { locale })
      }
      data-testid={testId}
    >
      <div className="flex flex-col gap-6 pt-4">
        {role === "auto_title" ? (
          <RoleFallbackEditor
            role={role}
            entries={vm.fallbackChain}
            options={options}
            errors={errors}
            disabled={disabled}
            testId={`${testId}-fallback`}
            onAdd={onAdd}
            onRemove={onRemove}
            onUpdate={onUpdate}
            registerFieldRef={registerFieldRef}
          />
        ) : null}
        {provenanceKeys.length > 0 ? (
          <div className="flex flex-col gap-1.5" data-testid={`${testId}-provenance`}>
            <span className="text-form-label font-medium text-muted-foreground">
              {m.settings_providers_config_provenance({}, { locale })}
            </span>
            <div className="flex flex-wrap items-center gap-1.5">
              {provenanceKeys.map(key => (
                <SettingsProvChip key={key}>
                  {key} · {status.provenance[key]}
                </SettingsProvChip>
              ))}
            </div>
          </div>
        ) : null}
      </div>
    </SettingsAdvancedFold>
  );
}
