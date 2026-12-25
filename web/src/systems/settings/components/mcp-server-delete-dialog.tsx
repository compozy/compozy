import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { Trash2 } from "@compozy/ui/icons";

import { ConfirmDialog } from "@compozy/ui";

import { inlineMessage } from "@/lib/inline-message";

import type { SettingsMCPServerEntry } from "../types";

import { SettingsSourceBadge } from "./settings-source-badge";

interface MCPServerDeleteDialogProps {
  /** A manual definition only; extension-provided servers are never deleted here. */
  target: SettingsMCPServerEntry | null;
  error: string | null;
  isDeleting: boolean;
  onClose: () => void;
  onConfirm: () => void;
}

/**
 * Removes exactly the definition the daemon resolved for the row — its effective source and
 * scope, not the scope selected on the page. The daemon also deletes the keys and sign-in saved
 * for it; when another source defines the same server, that copy takes over and the note says so.
 */
export function MCPServerDeleteDialog({
  target,
  error,
  isDeleting,
  onClose,
  onConfirm,
}: MCPServerDeleteDialogProps) {
  const locale = useLocale();

  const next = target?.source_metadata.shadowed_sources?.[0];

  return (
    <ConfirmDialog
      open={Boolean(target)}
      tone="destructive"
      icon={Trash2}
      title={
        target
          ? m.settings_mcp_remove_name({ name: target.name }, { locale })
          : m.settings_mcp_remove_server({}, { locale })
      }
      description={m.settings_mcp_sessions_stop_using_it_from_their_next_message({}, { locale })}
      note={
        target && next ? (
          <span data-testid="settings-mcp-servers-delete-shadowed">
            {inlineMessage(
              (source, name) =>
                m.settings_mcp_source_also_has_name_server({ source, name }, { locale }),
              <SettingsSourceBadge source={next} />,
              <span className="font-mono">{target.name}</span>
            )}
          </span>
        ) : undefined
      }
      noteTone="info"
      error={error}
      isPending={isDeleting}
      cancelLabel={m.settings_mcp_cancel({}, { locale })}
      confirmLabel={m.settings_mcp_remove_server_9({}, { locale })}
      confirmIcon={Trash2}
      contentProps={{ "data-testid": "settings-mcp-servers-delete" }}
      noteProps={{ "data-testid": "settings-mcp-servers-delete-fallback" }}
      errorProps={{ "data-testid": "settings-mcp-servers-delete-error" }}
      cancelButtonProps={{
        "data-testid": "settings-mcp-servers-delete-cancel",
        disabled: isDeleting,
      }}
      confirmButtonProps={{
        "data-testid": "settings-mcp-servers-delete-confirm",
      }}
      onConfirm={onConfirm}
      onOpenChange={open => {
        if (!open) onClose();
      }}
    />
  );
}
