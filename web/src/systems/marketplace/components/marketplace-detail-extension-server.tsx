import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { Plug, Settings2 } from "@compozy/ui/icons";

import { Button, Disclosure, PropertyRow } from "@compozy/ui";

import {
  authorizeLabel,
  deriveMCPAuthFilter,
  MCPOverrideEditor,
  MCPSignInPopover,
  useMCPDefinitionAuthorization,
  useMCPOverrideEditor,
  type SettingsMCPServerEntry,
} from "@/systems/settings";

import { useMarketplaceExtensionMCPServer } from "../hooks/use-marketplace-detail-mcp-server";
import type { MarketplaceExtensionServer } from "../types";
import { MarketplaceDetailRailCard, MarketplaceDetailRailNote } from "./marketplace-detail-shell";
import {
  liveExtensionServerStatus,
  marketplaceServerStatus,
  type MarketplaceServerStatusView,
} from "./marketplace-server-status";
import { MarketplaceServerStatusWord } from "./marketplace-server-status-word";

interface MarketplaceServerInput {
  id: string;
  /** Known on the catalog declaration; the installed inventory reports presence instead. */
  required?: boolean;
}

interface MarketplaceExtensionServerSectionProps {
  servers: readonly MarketplaceExtensionServer[];
  /** The entry's declared inputs; the daemon binds them to the servers at publication. */
  inputs: readonly MarketplaceServerInput[];
  /** Installed only: inputs the daemon reports unresolved (`missing_inputs`). */
  missingInputs?: readonly string[];
  /** Installed entries read live status and gain Authorize / Edit configuration. */
  installed?: boolean;
  liveDataEnabled?: boolean;
}

/**
 * The detail's Server section: one rail card per declared server (stable identity = owner +
 * logical name). Before install it shows what the server needs (sign-in, inputs); once installed,
 * the truthful status and the owner-qualified Authorize / Edit configuration actions. Launch ·
 * Scope · Owner · runtime name stay under "Technical details". Absent when there is no server.
 */
function MarketplaceExtensionServerSection({
  servers,
  inputs,
  missingInputs = [],
  installed = false,
  liveDataEnabled = true,
}: MarketplaceExtensionServerSectionProps) {
  if (servers.length === 0) return null;
  if (!installed) {
    return (
      <>
        {servers.map(server => (
          <MarketplaceExtensionServerSummaryCard
            inputs={inputs}
            key={serverIdentity(server)}
            server={server}
          />
        ))}
      </>
    );
  }
  return (
    <MarketplaceExtensionServerInstalledCards
      inputs={inputs}
      liveDataEnabled={liveDataEnabled}
      missingInputs={missingInputs}
      servers={servers}
    />
  );
}

/** Installed: one authorize flow and one override editor shared by every server card. */
function MarketplaceExtensionServerInstalledCards({
  servers,
  inputs,
  missingInputs,
  liveDataEnabled,
}: {
  servers: readonly MarketplaceExtensionServer[];
  inputs: readonly MarketplaceServerInput[];
  missingInputs: readonly string[];
  liveDataEnabled: boolean;
}) {
  const authorization = useMCPDefinitionAuthorization();
  const override = useMCPOverrideEditor();
  return (
    <>
      {servers.map(server => (
        <MarketplaceExtensionServerLiveCard
          inputs={inputs}
          key={serverIdentity(server)}
          liveDataEnabled={liveDataEnabled}
          missingInputs={missingInputs}
          onAuthorize={(entry, trigger) => {
            const filter = deriveMCPAuthFilter(entry);
            if (filter) authorization.authorize.requestAuthorize(filter, entry, trigger);
          }}
          onEdit={override.openEdit}
          server={server}
        />
      ))}
      <MCPSignInPopover authorize={authorization.authorize} server={authorization.server} />
      {override.editorProps ? <MCPOverrideEditor {...override.editorProps} /> : null}
    </>
  );
}

function MarketplaceExtensionServerSummaryCard({
  server,
  inputs,
}: {
  server: MarketplaceExtensionServer;
  inputs: readonly MarketplaceServerInput[];
}) {
  const locale = useLocale();

  return (
    <MarketplaceDetailRailCard
      data-testid={`marketplace-extension-server-${server.name}`}
      icon={Plug}
      summary={server.name}
      title={m.marketplace_server({}, { locale })}
    >
      <div className="px-3.5">
        <MarketplaceServerAccessRows inputs={inputs} server={server} />
        <Disclosure label={m.marketplace_technical_details({}, { locale })}>
          <MarketplaceServerTechnicalRows server={server} />
        </Disclosure>
      </div>
    </MarketplaceDetailRailCard>
  );
}

function MarketplaceExtensionServerLiveCard({
  server,
  inputs,
  missingInputs,
  liveDataEnabled,
  onAuthorize,
  onEdit,
}: {
  server: MarketplaceExtensionServer;
  inputs: readonly MarketplaceServerInput[];
  missingInputs: readonly string[];
  liveDataEnabled: boolean;
  onAuthorize: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  onEdit: (entry: SettingsMCPServerEntry) => void;
}) {
  const locale = useLocale();

  const live = useMarketplaceExtensionMCPServer(server, liveDataEnabled);
  const status: MarketplaceServerStatusView | null =
    missingInputs.length > 0
      ? marketplaceServerStatus("needs_configuration", locale)
      : ((live.server ? liveExtensionServerStatus(live.server, locale) : null) ??
        marketplaceServerStatus(server.status, locale));
  return (
    <MarketplaceDetailRailCard
      data-testid={`marketplace-extension-server-${server.name}`}
      icon={Plug}
      summary={status?.label ?? server.name}
      // The first row repeats the status, never the name.
      summaryWhenClosed={status !== null}
      title={m.marketplace_server({}, { locale })}
    >
      <div className="px-3.5">
        {status ? (
          <PropertyRow
            editor={
              <MarketplaceServerStatusWord
                data-testid={`marketplace-extension-server-status-${server.name}`}
                view={status}
              />
            }
            label={m.marketplace_status({}, { locale })}
          />
        ) : null}
      </div>
      <MarketplaceExtensionServerActions
        server={server}
        live={live}
        missingInputs={missingInputs}
        onAuthorize={onAuthorize}
        onEdit={onEdit}
      />
      <div className="px-3.5">
        <Disclosure label={m.marketplace_technical_details({}, { locale })}>
          <MarketplaceServerAccessRows
            inputs={inputs}
            missingInputs={missingInputs}
            server={server}
          />
          <MarketplaceServerTechnicalRows server={server} showRuntimeName />
        </Disclosure>
      </div>
    </MarketplaceDetailRailCard>
  );
}

/** Auth · Inputs: what the server needs from the user. Every value is a payload field. */
function MarketplaceServerAccessRows({
  server,
  inputs,
  missingInputs = [],
}: {
  server: MarketplaceExtensionServer;
  inputs: readonly MarketplaceServerInput[];
  missingInputs?: readonly string[];
}) {
  const locale = useLocale();

  const auth = formatServerAuth(server.auth, locale);
  const missing = missingInputs.length;
  return (
    <>
      <PropertyRow label={m.marketplace_sign_in({}, { locale })} valueTitle={auth.title}>
        {auth.label}
      </PropertyRow>
      <PropertyRow
        label={m.marketplace_inputs_2({}, { locale })}
        valueTitle={inputs.length ? inputs.map(input => input.id).join(", ") : undefined}
      >
        {inputs.length === 0 ? (
          m.marketplace_inputs_none({}, { locale })
        ) : (
          <span className="inline-flex min-w-0 items-center gap-1.5">
            <span className="truncate">{formatInputsCount(inputs, locale)}</span>
            {missing > 0 ? (
              <span
                className="text-eyebrow font-medium text-warning"
                data-testid={`marketplace-extension-server-missing-inputs-${server.name}`}
              >
                {m.marketplace_missing_missing({ missing }, { locale })}
              </span>
            ) : null}
          </span>
        )}
      </PropertyRow>
    </>
  );
}

/** Launch · Scope · Owner (· runtime name): operator facts kept one step deeper. */
function MarketplaceServerTechnicalRows({
  server,
  showRuntimeName = false,
}: {
  server: MarketplaceExtensionServer;
  showRuntimeName?: boolean;
}) {
  const locale = useLocale();

  const launch = [server.transport, server.launch].filter(value => value?.trim()).join(" · ");
  const scope = formatServerScope(server, locale);
  return (
    <>
      <PropertyRow
        label={m.marketplace_launch({}, { locale })}
        mono
        valueTitle={launch || undefined}
      >
        {launch || "—"}
      </PropertyRow>
      {scope ? (
        <PropertyRow label={m.marketplace_scope({}, { locale })}>{scope}</PropertyRow>
      ) : null}
      {server.owner?.trim() ? (
        <PropertyRow label={m.marketplace_owner({}, { locale })} mono>
          {server.owner}
        </PropertyRow>
      ) : null}
      {showRuntimeName && server.runtime_name?.trim() ? (
        <PropertyRow label={m.marketplace_runtime_name({}, { locale })} mono>
          <span data-testid={`marketplace-extension-server-runtime-name-${server.name}`}>
            {server.runtime_name}
          </span>
        </PropertyRow>
      ) : null}
    </>
  );
}

function serverIdentity(server: MarketplaceExtensionServer): string {
  return `${server.owner}:${server.name}`;
}

function formatInputsCount(
  inputs: readonly MarketplaceServerInput[],
  locale = getLocale()
): string {
  const total = inputs.length;
  const required = inputs.filter(input => input.required === true).length;
  const noun =
    total === 1 ? m.marketplace_input({}, { locale }) : m.marketplace_inputs({}, { locale });
  if (required === 0) return `${total} ${noun}`;
  return required === total
    ? m.marketplace_total_noun_required({ total, noun }, { locale })
    : m.marketplace_total_noun_required_required({ total, noun, required }, { locale });
}

function formatServerAuth(
  auth: MarketplaceExtensionServer["auth"],
  locale = getLocale()
): {
  label: string;
  title?: string;
} {
  if (!auth || auth.method === "none") return { label: m.marketplace_none({}, { locale }) };
  const parts = [auth.method === "oauth" ? "OAuth" : auth.method];
  if (auth.issuer_url?.trim()) parts.push(issuerHost(auth.issuer_url));
  const scopes = auth.scopes?.filter(scope => scope.trim()) ?? [];
  if (scopes.length)
    parts.push(m.marketplace_scopes_value({ value: scopes.join(", ") }, { locale }));
  const label = parts.join(" · ");
  const registration = auth.registration?.trim();
  return {
    label,
    title: registration
      ? m.marketplace_label_registration_registration({ label, registration }, { locale })
      : label,
  };
}

function issuerHost(issuerUrl: string): string {
  try {
    return new URL(issuerUrl).host || issuerUrl;
  } catch {
    return issuerUrl;
  }
}

function formatServerScope(
  server: MarketplaceExtensionServer,
  locale = getLocale()
): string | null {
  const profile = server.profile?.trim();
  const profileWord =
    profile && profile !== "default"
      ? m.marketplace_profile_profile_2({ profile }, { locale })
      : "";
  if (server.scope === "workspace" && server.workspace_id?.trim()) {
    return m.marketplace_this_project_profileword({ profileWord }, { locale });
  }
  if (server.scope === "global")
    return m.marketplace_all_projects_profileword({ profileWord }, { locale });
  return server.scope?.trim() ? `${server.scope}${profileWord}` : null;
}

export { MarketplaceExtensionServerSection };
export type { MarketplaceExtensionServerSectionProps };

function MarketplaceExtensionServerActions({
  server,
  live,
  missingInputs,
  onAuthorize,
  onEdit,
}: {
  server: MarketplaceExtensionServer;
  live: ReturnType<typeof useMarketplaceExtensionMCPServer>;
  missingInputs: readonly string[];
  onAuthorize: (entry: SettingsMCPServerEntry, trigger: HTMLElement) => void;
  onEdit: (entry: SettingsMCPServerEntry) => void;
}) {
  const locale = useLocale();

  const entry = live.server;
  if (!server.runtime_name?.trim())
    return (
      <MarketplaceDetailRailNote>
        {m.marketplace_not_running_yet({}, { locale })}
      </MarketplaceDetailRailNote>
    );
  const repair = missingInputs.length === 0 && entry ? authorizeLabel(entry, locale) : null;
  return (
    <>
      {entry ? (
        <div
          className="flex flex-wrap items-center gap-1.5 px-3.5 pt-1.5 pb-1"
          data-testid={`marketplace-extension-server-actions-${server.name}`}
        >
          {repair ? (
            <Button
              data-setup-target="authorize"
              data-testid={`marketplace-extension-server-authorize-${server.name}`}
              onClick={event => onAuthorize(entry, event.currentTarget)}
              size="sm"
              type="button"
              variant="neutral"
            >
              {repair}
            </Button>
          ) : null}
          <Button
            data-setup-target={
              missingInputs.length > 0 ? m.marketplace_inputs({}, { locale }) : undefined
            }
            data-testid={`marketplace-extension-server-edit-${server.name}`}
            onClick={() => onEdit(entry)}
            size="sm"
            type="button"
            variant="ghost"
          >
            <Settings2 aria-hidden="true" />
            {m.marketplace_edit_configuration({}, { locale })}
          </Button>
        </div>
      ) : live.query.error ? (
        <div className="flex items-center gap-2 px-3.5 pt-1.5 pb-1">
          <span className="text-eyebrow text-faint">
            {m.marketplace_live_status_unavailable({}, { locale })}
          </span>
          <Button onClick={() => void live.query.refetch()} size="xs" type="button" variant="ghost">
            {m.marketplace_retry({}, { locale })}
          </Button>
        </div>
      ) : null}{" "}
    </>
  );
}
