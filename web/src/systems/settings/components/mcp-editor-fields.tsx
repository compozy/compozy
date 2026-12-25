import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import {
  Eyebrow,
  Field,
  FieldDescription,
  FieldError,
  FormSection,
  Input,
  NativeSelect,
  NativeSelectOption,
  RadioCardGroup,
} from "@compozy/ui";
import { FolderOpen, Globe } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import type { SettingsMCPServerTarget } from "../types";

import { mcpTargetLabel } from "./mcp-server-labels";

export function MCPFieldLabel({
  htmlFor,
  hint,
  children,
}: {
  htmlFor?: string;
  hint?: string;
  children: ReactNode;
}) {
  return (
    <label
      className="mb-1.5 flex flex-wrap items-center gap-2 text-form-label font-medium text-fg"
      htmlFor={htmlFor}
    >
      {children}
      {hint ? <Eyebrow className="ms-auto text-muted-foreground">{hint}</Eyebrow> : null}
    </label>
  );
}

/** Where a new server applies: every project (user scope) or the open project only. */
export interface MCPScopeChoice {
  value: "user" | "workspace";
  projectName: string;
  /** An existing server keeps the scope its definition lives in. */
  disabled?: boolean;
  onChange?: (scope: "user" | "workspace") => void;
}

/**
 * "Name and where to use it": the section title names the field, so the input carries only an
 * accessible name. The name is the tool prefix agents see, so it locks once the server exists.
 */
export function MCPNameSection({
  name,
  isCreate,
  error,
  scopeChoice,
  onBlur,
  onChange,
}: {
  name: string;
  isCreate: boolean;
  error?: string;
  scopeChoice?: MCPScopeChoice;
  onBlur?: () => void;
  onChange: (name: string) => void;
}) {
  const locale = useLocale();

  return (
    <FormSection
      data-testid="settings-mcp-editor-identity"
      icon={FolderOpen}
      title={m.settings_mcp_name_and_where_to_use_it({}, { locale })}
    >
      <Field data-invalid={error ? "true" : undefined}>
        <Input
          aria-describedby="mcp-editor-name-description"
          aria-invalid={error ? true : undefined}
          aria-label={m.settings_mcp_name({}, { locale })}
          className="font-mono"
          data-testid="settings-mcp-servers-editor-name-input"
          disabled={!isCreate}
          id="mcp-editor-name"
          onBlur={onBlur}
          onChange={event => onChange(event.target.value)}
          placeholder={m.settings_mcp_name_like_linear({}, { locale })}
          value={name}
        />
        {error ? <FieldError>{error}</FieldError> : null}
        <FieldDescription id="mcp-editor-name-description">
          {isCreate
            ? m.settings_mcp_agents_see_this_name_next_to_its_tools({}, { locale })
            : m.settings_mcp_agents_know_the_server_by_this_name_so({}, { locale })}
        </FieldDescription>
      </Field>
      {scopeChoice ? (
        <RadioCardGroup
          aria-label={m.settings_mcp_use_it_in({}, { locale })}
          className="grid-cols-1 @sm/editor:grid-cols-2"
          data-testid="settings-mcp-servers-editor-scope"
          disabled={scopeChoice.disabled}
          onValueChange={value => scopeChoice.onChange?.(value)}
          options={[
            {
              value: "user",
              icon: Globe,
              title: m.settings_mcp_all_projects({}, { locale }),
              "data-testid": "settings-mcp-servers-editor-scope-user",
            },
            {
              value: "workspace",
              icon: FolderOpen,
              title: m.settings_mcp_only_project_name(
                { project_name: scopeChoice.projectName },
                { locale }
              ),
              titleClassName: "min-w-0 flex-1 wrap-anywhere whitespace-normal",
              "data-testid": "settings-mcp-servers-editor-scope-workspace",
            },
          ]}
          value={scopeChoice.value}
        />
      ) : null}
    </FormSection>
  );
}

export function MCPTargetField({
  target,
  availableTargets,
  onChange,
}: {
  target: SettingsMCPServerTarget;
  availableTargets: SettingsMCPServerTarget[];
  onChange: (target: SettingsMCPServerTarget) => void;
}) {
  const locale = useLocale();

  return (
    <div>
      <MCPFieldLabel htmlFor="mcp-editor-target">
        {m.settings_mcp_saved_in({}, { locale })}
      </MCPFieldLabel>
      <NativeSelect
        id="mcp-editor-target"
        className="font-mono"
        value={target}
        onChange={event => onChange(event.target.value as SettingsMCPServerTarget)}
        data-testid="settings-mcp-servers-editor-target-input"
      >
        {availableTargets.map(candidate => (
          <NativeSelectOption key={candidate} value={candidate}>
            {mcpTargetLabel(candidate, locale)}
          </NativeSelectOption>
        ))}
      </NativeSelect>
    </div>
  );
}
