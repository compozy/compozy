import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";

import {
  Button,
  ListingToolbar,
  NativeSelect,
  NativeSelectOption,
  HelpTip,
  PillGroup,
  SkeletonText,
} from "@compozy/ui";

import { useSettingsMCPPage } from "@/systems/settings/hooks/use-settings-mcp-page";
import {
  authorizeLabel,
  isExtensionOwnedMCPServer,
  isMCPApprovalWaiting,
  MCPServersManagementBody,
  MCPServersManagementDialogs,
  SettingsPageFrame,
  useSettingsTopbar,
  type MCPAuthNoticeTarget,
} from "@/systems/settings";

type MCPScopeLane = "user" | "workspace";

/**
 * Settings › MCP servers: the canonical management location for every MCP definition the daemon
 * resolves — hand-configured servers and the ones extensions provide, listed under their owner so
 * same-name definitions coexist visibly. The scope lane follows the shell's profile lens: Personal
 * (or the acting profile) versus one project; rows still act on the scope the daemon returned them
 * from, never on the lane selected here.
 */
export function MCPSettingsPage({ mcpAuthTarget }: { mcpAuthTarget?: MCPAuthNoticeTarget } = {}) {
  const locale = useLocale();

  const page = useSettingsMCPPage(mcpAuthTarget);
  useSettingsTopbar({
    actions: (
      <Button
        data-testid="settings-page-mcp-create"
        onClick={page.openCreate}
        size="sm"
        type="button"
        variant="secondary"
      >
        <Plus aria-hidden="true" />
        {m.web_routes_add_mcp_server({}, { locale })}
      </Button>
    ),
  });

  const needingAuthorization = page.servers.filter(
    server => authorizeLabel(server, locale) !== null
  ).length;
  const fromExtensions = page.servers.filter(isExtensionOwnedMCPServer).length;
  const waitingApproval = page.servers.filter(isMCPApprovalWaiting).length;
  const fromAgents = page.runtime.snapshots.reduce(
    (sum, snapshot) => sum + snapshot.servers.length,
    0
  );

  return (
    <SettingsPageFrame
      meta={[
        {
          key: "servers",
          content: page.collection.isPending ? (
            <SkeletonText className="w-16" />
          ) : (
            <span data-testid="settings-page-mcp-count">
              {(page.servers.length === 1 ? m.web_routes_servers_one : m.web_routes_servers_many)(
                { count: page.servers.length.toLocaleString(locale) },
                { locale }
              )}
            </span>
          ),
        },
        ...(fromExtensions > 0
          ? [
              {
                key: "extensions",
                content: (
                  <span data-testid="settings-page-mcp-extension-count">
                    {fromExtensions}
                    {m.web_routes_from_extensions({}, { locale })}
                  </span>
                ),
              },
            ]
          : []),
        ...(fromAgents > 0
          ? [
              {
                key: "runtimes",
                content: (
                  <span data-testid="settings-page-mcp-runtime-count">
                    {fromAgents}
                    {m.web_routes_from_your_coding_agents({}, { locale })}
                  </span>
                ),
              },
            ]
          : []),
        ...(waitingApproval > 0
          ? [
              {
                key: "approval",
                content: (
                  <span data-testid="settings-page-mcp-waiting-approval">
                    {waitingApproval}
                    {m.web_routes_waiting_for_approval({}, { locale })}
                  </span>
                ),
              },
            ]
          : []),
        ...(needingAuthorization > 0
          ? [
              {
                key: "authorization",
                content: (
                  <span data-testid="settings-page-mcp-needs-authorization">
                    {(needingAuthorization === 1
                      ? m.web_routes_authorization_one
                      : m.web_routes_authorization_many)(
                      { count: needingAuthorization.toLocaleString(locale) },
                      { locale }
                    )}
                  </span>
                ),
              },
            ]
          : []),
      ]}
      restart={page.page.restart}
      slug="mcp"
      width="wide"
    >
      <div className="flex flex-col gap-3">
        <ListingToolbar data-testid="settings-page-mcp-toolbar">
          <ListingToolbar.Leading className="min-w-0 flex-wrap">
            <MCPScopeSelector page={page} />
            <div className="flex min-w-0 grow basis-search-input items-center gap-2">
              <ListingToolbar.Search
                aria-label={m.web_routes_search_mcp_servers({}, { locale })}
                containerClassName="grow"
                data-testid="settings-page-mcp-search"
                kbd={null}
                onChange={page.setQuery}
                placeholder={m.web_routes_search_servers({}, { locale })}
                value={page.query}
              />
              <HelpTip className="shrink-0" label={m.web_routes_about_mcp_servers({}, { locale })}>
                {m.web_routes_compozyos_servers_work_in_every_session_servers_you({}, { locale })}
              </HelpTip>
            </div>
          </ListingToolbar.Leading>
        </ListingToolbar>
        <MCPServersManagementBody management={page} />
      </div>

      <MCPServersManagementDialogs management={page} />
    </SettingsPageFrame>
  );
}

type MCPPageModel = ReturnType<typeof useSettingsMCPPage>;

function MCPScopeSelector({ page }: { page: MCPPageModel }) {
  const locale = useLocale();

  const lane: MCPScopeLane = page.workspaceId ? "workspace" : "user";
  const personalLabel =
    page.profile === "default"
      ? m.web_routes_personal({}, { locale })
      : m.web_routes_profile_profile({ profile: page.profile }, { locale });
  const firstWorkspace = page.workspaces[0];
  return (
    <div
      className="flex min-w-0 max-w-full flex-wrap items-center gap-2.5"
      data-testid="settings-page-mcp-scope"
    >
      <PillGroup<MCPScopeLane>
        aria-label={m.web_routes_show_servers_for({}, { locale })}
        items={[
          {
            value: "user",
            label: (
              <bdi className="leading-normal wrap-anywhere whitespace-normal">{personalLabel}</bdi>
            ),
            testId: "settings-page-mcp-scope-user",
          },
          {
            value: "workspace",
            label: m.web_routes_project({}, { locale }),
            disabled: page.workspaces.length === 0,
            testId: "settings-page-mcp-scope-workspace",
          },
        ]}
        onChange={next =>
          page.selectWorkspace(next === "user" ? null : (firstWorkspace?.id ?? null))
        }
        size="sm"
        value={lane}
      />
      {lane === "workspace" ? (
        <NativeSelect
          aria-label={m.web_routes_project({}, { locale })}
          className="w-56 max-w-full"
          data-testid="settings-page-mcp-workspace"
          onChange={event => page.selectWorkspace(event.target.value || null)}
          value={page.workspaceId ?? ""}
        >
          {page.workspaces.map(workspace => (
            <NativeSelectOption key={workspace.id} value={workspace.id}>
              {workspace.name}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      ) : null}
    </div>
  );
}
