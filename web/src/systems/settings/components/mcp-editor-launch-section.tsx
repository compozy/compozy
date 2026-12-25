import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { Input, NativeSelect, NativeSelectOption } from "@compozy/ui";

import type { MCPDraft } from "../lib/mcp-editor-model";

import { MCPFieldLabel } from "./mcp-editor-fields";

interface MCPLaunchFieldsProps {
  draft: MCPDraft;
  onChange: (updater: (draft: MCPDraft) => MCPDraft) => void;
}

/** More options for a local program: the folder it starts in and the home folder it gets. */
export function MCPLaunchFields({ draft, onChange }: MCPLaunchFieldsProps) {
  const locale = useLocale();

  return (
    <>
      <div>
        <MCPFieldLabel htmlFor="mcp-editor-cwd">
          {m.settings_mcp_start_folder({}, { locale })}
        </MCPFieldLabel>
        <Input
          aria-describedby="mcp-editor-cwd-description"
          className="font-mono"
          data-testid="settings-mcp-servers-editor-cwd-input"
          dir="ltr"
          id="mcp-editor-cwd"
          onChange={event => {
            const cwd = event.target.value;
            onChange(current => ({ ...current, cwd }));
          }}
          value={draft.cwd ?? ""}
        />
        <p className="mt-1.5 text-form-hint text-muted-foreground" id="mcp-editor-cwd-description">
          {m.settings_mcp_start_folder_default({}, { locale })}
        </p>
      </div>
      <div>
        <MCPFieldLabel htmlFor="mcp-editor-home-policy">
          {m.settings_mcp_home_folder({}, { locale })}
        </MCPFieldLabel>
        <NativeSelect
          aria-describedby="mcp-editor-home-policy-description"
          data-testid="settings-mcp-servers-editor-home-policy-input"
          id="mcp-editor-home-policy"
          onChange={event => {
            const homePolicy = event.target.value === "operator" ? "operator" : "isolated";
            onChange(current => ({ ...current, homePolicy }));
          }}
          value={draft.homePolicy ?? "isolated"}
        >
          <NativeSelectOption value="isolated">
            {m.settings_mcp_home_private({}, { locale })}
          </NativeSelectOption>
          <NativeSelectOption value="operator">
            {m.settings_mcp_home_yours({}, { locale })}
          </NativeSelectOption>
        </NativeSelect>
        <p
          className="mt-1.5 text-form-hint text-muted-foreground"
          id="mcp-editor-home-policy-description"
        >
          {m.settings_mcp_home_folder_when_yours({}, { locale })}
        </p>
      </div>
    </>
  );
}

/** The longest time that one tool call of this server can take. */
export function MCPToolTimeLimitField({ draft, onChange }: MCPLaunchFieldsProps) {
  const locale = useLocale();

  return (
    <div>
      <MCPFieldLabel htmlFor="mcp-editor-tool-timeout">
        {m.settings_mcp_tool_time_limit({}, { locale })}
      </MCPFieldLabel>
      <Input
        aria-describedby="mcp-editor-tool-timeout-description"
        className="font-mono"
        data-testid="settings-mcp-servers-editor-tool-timeout-input"
        id="mcp-editor-tool-timeout"
        onChange={event => {
          const toolTimeout = event.target.value;
          onChange(current => ({ ...current, toolTimeout }));
        }}
        value={draft.toolTimeout ?? ""}
      />
      <p
        className="mt-1.5 text-form-hint text-muted-foreground"
        id="mcp-editor-tool-timeout-description"
      >
        {m.settings_mcp_tool_time_limit_format({}, { locale })}
      </p>
    </div>
  );
}
