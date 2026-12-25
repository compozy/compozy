import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { Switch } from "@compozy/ui";

import type { MCPDraft } from "../lib/mcp-editor-model";
import { SettingsFieldRow } from "./settings-field-row";

/** More options for a remote server: whether it signs in with OAuth. */
export function MCPEditorOAuthSection({
  draft,
  hasSavedOAuth,
  onChange,
}: {
  draft: MCPDraft;
  hasSavedOAuth: boolean;
  onChange: (updater: (draft: MCPDraft) => MCPDraft) => void;
}) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-1.5" data-testid="settings-mcp-editor-oauth">
      <SettingsFieldRow
        // The fold already pads its content, so the row drops the inset it has inside a panel.
        className="min-h-0 px-0 py-0"
        label={m.settings_mcp_use_oauth({}, { locale })}
        control={
          <Switch
            aria-label={m.settings_mcp_use_oauth({}, { locale })}
            checked={draft.oauth.enabled}
            disabled={Boolean(draft.headersEndpoint) && !hasSavedOAuth}
            onCheckedChange={enabled =>
              onChange(current => ({
                ...current,
                oauth: { ...current.oauth, enabled },
              }))
            }
          />
        }
      />
      <p className="text-form-hint text-muted-foreground">
        {draft.headersEndpoint
          ? m.settings_mcp_this_server_has_configured_headers_to_change_its({}, { locale })
          : m.settings_mcp_compozyos_finds_out_how_it_signs_in_when({}, { locale })}
      </p>
    </div>
  );
}
