import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { Button } from "@compozy/ui";

import type { RolesRuntimeOptions } from "../hooks/use-roles-runtime-options";
import type { RoleRuntimeValue } from "../lib/roles-config";
import type { RoleViewModel } from "../lib/roles-view-model";
import { RoleEffectiveHint } from "./role-effective-hint";
import { RoleRuntimeSelector } from "./role-runtime-selector";
import { SettingsFieldRow } from "./settings-field-row";
import { AgentCommandSelect } from "@/systems/agent";

export interface RoleRoutingFieldsProps {
  vm: RoleViewModel;
  options: RolesRuntimeOptions;
  disabled?: boolean;
  testId: string;
  onAgentChange: (agent: string) => void;
  onRuntimeChange: (value: RoleRuntimeValue) => void;
  onClearRuntime: () => void;
}

/**
 * The two decisions that define a role's route: which agent it runs as, and
 * which runtime that agent uses. Both read their effective value from the
 * daemon projection rather than restating the draft.
 */
export function RoleRoutingFields({
  vm,
  options,
  disabled,
  testId,
  onAgentChange,
  onRuntimeChange,
  onClearRuntime,
}: RoleRoutingFieldsProps) {
  const locale = useLocale();

  const runtimeLabelId = `${useId().replace(/:/g, "")}-runtime-label`;
  const noProviders = !options.loading && options.providers.length === 0;

  return (
    <>
      {vm.role === "auto_title" ? (
        <SettingsFieldRow
          data-testid={`${testId}-agent`}
          label={m.settings_providers_agent({}, { locale })}
          help={m.settings_providers_route_to_a_catalog_agent_or_keep_the({}, { locale })}
          description={
            <RoleEffectiveHint
              effective={vm.effective.agent ?? null}
              emptyLabel={m.settings_providers_decided_when_the_role_runs({}, { locale })}
            />
          }
          control={
            <AgentCommandSelect
              agents={options.agents}
              value={vm.agent || null}
              clearLabel={m.settings_providers_role_default({}, { locale })}
              disabled={disabled}
              fieldLabel={m.settings_providers_agent({}, { locale })}
              className="w-64"
              triggerTestId={`${testId}-agent-select`}
              onChange={next => onAgentChange(next ?? "")}
            />
          }
        />
      ) : null}
      <SettingsFieldRow
        data-testid={`${testId}-runtime`}
        label={<span id={runtimeLabelId}>{m.settings_providers_model({}, { locale })}</span>}
        helpLabel={m.settings_providers_about_model({}, { locale })}
        help={m.settings_providers_provider_model_and_reasoning_effort_for_this_role(
          {},
          { locale }
        )}
        description={
          noProviders ? (
            <span className="mt-0.5 block text-form-hint text-warning">
              {m.settings_providers_no_providers_configured_yet({}, { locale })}
            </span>
          ) : (
            <RoleEffectiveHint
              effective={vm.routeSummary}
              emptyLabel={m.settings_providers_decided_when_the_role_runs({}, { locale })}
            />
          )
        }
        control={
          <div className="flex min-w-0 flex-wrap items-center gap-2 [&>*]:max-w-full">
            {vm.hasRuntimeOverride ? (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={disabled}
                data-testid={`${testId}-runtime-clear`}
                onClick={onClearRuntime}
              >
                {vm.role === "auto_title"
                  ? m.settings_providers_clear_override({}, { locale })
                  : m.settings_providers_automatic({}, { locale })}
              </Button>
            ) : null}
            <RoleRuntimeSelector
              backgroundRole={vm.role !== "auto_title"}
              value={vm.runtime}
              options={options}
              disabled={disabled}
              ariaLabelledby={runtimeLabelId}
              triggerTestId={`${testId}-runtime-select`}
              onChange={onRuntimeChange}
            />
          </div>
        }
      />
    </>
  );
}
