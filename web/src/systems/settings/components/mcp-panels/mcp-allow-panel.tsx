import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { FileText, FolderOpen, Globe, Home, ShieldCheck, Terminal } from "@compozy/ui/icons";

import { Button, PopoverPanel } from "@compozy/ui";

import type { MCPAllowPanelLaunch, MCPAllowPanelStart } from "../../lib/mcp-allow-launch";
import type { MCPApprovalReason } from "../../lib/mcp-runtime-view-model";
import { MCPCommandBlock, MCPPanelFact } from "./mcp-panel-parts";

export interface MCPAllowPanelProps {
  server: string;
  reason: MCPApprovalReason;
  launch: MCPAllowPanelLaunch | null;
  /** The project file that defines it, when known. */
  source?: string;
  /** Settings allows for the project at once; a chat picks it up on its next message. */
  appliesOn?: "now" | "next-message";
  allowing?: boolean;
  onAllow: () => void;
  onClose: () => void;
}

function fileName(path: string): string {
  return path.split(/[\\/]/).filter(Boolean).at(-1) ?? path;
}

function allowPanelSubtitle(
  reason: MCPApprovalReason,
  source: string | undefined,
  locale: Locale = getLocale()
): string {
  const file = source ? fileName(source) : undefined;
  if (reason === "changed") {
    return file
      ? m.settings_mcp_changed_in_file_since_you_allowed_it({ file }, { locale })
      : m.settings_mcp_changed_in_a_project_file_since_you_allowed({}, { locale });
  }
  return file
    ? m.settings_mcp_added_by_file_in_this_project({ file }, { locale })
    : m.settings_mcp_added_by_a_file_in_this_project({}, { locale });
}

function homeKindLabel(home: string, locale: Locale = getLocale()): string {
  if (home === "operator") return m.settings_mcp_home_yours({}, { locale });
  if (home === "custom") return m.settings_mcp_home_from_definition({}, { locale });
  return m.settings_mcp_home_private({}, { locale });
}

/** The folder a local server starts in and the home folder it gets. */
function MCPStartFacts({ start }: { start: MCPAllowPanelStart }) {
  const locale = useLocale();

  return (
    <>
      <MCPPanelFact
        label={
          start.folder_error
            ? m.settings_mcp_it_cannot_start_in_its_folder({}, { locale })
            : m.settings_mcp_it_starts_in({}, { locale })
        }
        icon={FolderOpen}
      >
        <MCPCommandBlock testId="mcp-allow-panel-folder">
          {start.folder_error || start.folder}
        </MCPCommandBlock>
      </MCPPanelFact>
      <MCPPanelFact label={m.settings_mcp_its_home_folder({}, { locale })} icon={Home}>
        <span data-testid="mcp-allow-panel-home" className="text-meta text-muted-foreground">
          {homeKindLabel(start.home, locale)}
        </span>
        {start.home_folder ? (
          <MCPCommandBlock testId="mcp-allow-panel-home-folder">
            {start.home_folder}
          </MCPCommandBlock>
        ) : null}
      </MCPPanelFact>
    </>
  );
}

/**
 * Review a server a project file added (or changed) before allowing it: the one fact needed to
 * decide is what it runs on this computer, in which folder and with which home folder.
 */
export function MCPAllowPanel({
  server,
  reason,
  launch,
  source,
  appliesOn = "now",
  allowing = false,
  onAllow,
  onClose,
}: MCPAllowPanelProps) {
  const locale = useLocale();

  return (
    <PopoverPanel
      data-testid="mcp-allow-panel"
      icon={ShieldCheck}
      tone="warning"
      title={<bdi>{m.settings_mcp_allow_server({ server }, { locale })}</bdi>}
      subtitle={<bdi>{allowPanelSubtitle(reason, source, locale)}</bdi>}
      onClose={onClose}
      footer={
        <>
          <Button type="button" size="sm" variant="ghost" className="ms-auto" onClick={onClose}>
            {m.settings_mcp_not_now({}, { locale })}
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={allowing}
            onClick={onAllow}
            data-testid="mcp-allow-panel-allow"
          >
            {appliesOn === "now"
              ? m.settings_mcp_allow({}, { locale })
              : m.settings_mcp_allow_from_next_message({}, { locale })}
          </Button>
        </>
      }
    >
      <p className="text-meta text-muted-foreground">
        <bdi>{m.settings_mcp_project_files_can_add_servers_that_run_on({}, { locale })}</bdi>
      </p>
      {launch ? (
        <MCPPanelFact
          label={
            launch.kind === "command"
              ? m.settings_mcp_it_runs({}, { locale })
              : m.settings_mcp_it_connects_to({}, { locale })
          }
          icon={launch.kind === "command" ? Terminal : Globe}
        >
          <MCPCommandBlock testId="mcp-allow-panel-launch">{launch.value}</MCPCommandBlock>
        </MCPPanelFact>
      ) : null}
      {launch?.start ? <MCPStartFacts start={launch.start} /> : null}
      {source ? (
        <MCPPanelFact label={m.settings_mcp_defined_in({}, { locale })} icon={FileText}>
          <span
            data-testid="mcp-allow-panel-source"
            className="font-mono text-mono-id break-all text-muted-foreground"
          >
            <bdi dir="ltr">{source}</bdi>
          </span>
        </MCPPanelFact>
      ) : null}
    </PopoverPanel>
  );
}
