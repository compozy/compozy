import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { Pencil, Save, Settings2, Trash2 } from "@compozy/ui/icons";
import { ViewTransition, type ReactNode } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  EntityModeToolbar,
  LaneTabs,
  Pill,
  VIEW_TRANSITION_CLASS,
  type DialogContentProps,
  type EntityMode,
} from "@compozy/ui";

import { useProviderDetailBody, type ProviderDetailMode } from "../hooks/use-provider-detail-body";
import { useProviderEditorTier } from "../hooks/use-provider-editor-tier";
import type { ProviderProxyRouteView } from "../lib/provider-proxy-view";
import { getProviderStateView, type ProviderStateView } from "../lib/provider-state";
import type { ProviderDraft, SettingsProviderEntry } from "../types";
import { ProviderEditForm } from "./provider-edit-form";
import { ProviderEnabledSwitch } from "./provider-enabled-switch";
import { ProviderInspectView } from "./provider-inspect-view";
import { SettingsSourceBadge } from "./settings-source-badge";

type DetailMode = ProviderDetailMode;

type DetailTab = "overview" | "configure";

export interface ProviderDetailDialogProps {
  open: boolean;
  mode: DetailMode;
  entry: SettingsProviderEntry | null;
  /**
   * The entry as the provider list holds it now. The Enabled switch reads it, so a toggle shows
   * while the editor keeps the entry it opened with. Defaults to `entry`.
   */
  liveEntry?: SettingsProviderEntry | null;
  draft: ProviderDraft | null;
  error: string | null;
  warnings: string[] | undefined;
  canSave: boolean;
  isSaving: boolean;
  isDeleting: boolean;
  onOpenChange: (open: boolean) => void;
  onDraftChange: (updater: (draft: ProviderDraft) => ProviderDraft) => void;
  onSwitchToEdit: () => void;
  onCancelEdit: () => void;
  onSave: () => void;
  onRequestDelete: () => void;
  onRefreshCatalog: () => void;
  /** The route of a provider that uses the provider proxy. It replaces the sign-in. */
  proxyRoute?: ProviderProxyRouteView | null;
  onOpenProxy?: () => void;
  /** Where focus goes when the dialog closes. */
  finalFocus?: DialogContentProps["finalFocus"];
}

/**
 * Provider detail on the shared entity-dialog shell (decision D1(b)): the
 * production dialog keeps inspect, edit, and create in one surface, and takes
 * the designed provider-sheet *body grammar* — `SettingsFieldRow` rows, auth
 * ownership cards, write-only credential slots — rather than the 576px sheet
 * host the artboards were drawn in.
 */
export function ProviderDetailDialog(props: ProviderDetailDialogProps) {
  const {
    open,
    mode,
    entry: provider,
    isSaving,
    onOpenChange,
    onSwitchToEdit,
    onCancelEdit,
  } = props;
  const [tier, setTier] = useProviderEditorTier(`${mode}:${provider?.name ?? "new"}`);
  const isEditing = mode === "edit" || mode === "create";

  // Overview and Configure differ a lot in height; the body follows a deferred copy of the view
  // and cross-fades between the two (its boundary below), instead of letting the dialog jump.
  const body = useProviderDetailBody({ mode, provider, draft: props.draft });
  const handleTabChange = (next: DetailTab) => {
    if (next === "configure" && mode === "inspect") onSwitchToEdit();
    if (next === "overview" && mode === "edit") onCancelEdit();
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange} disablePointerDismissal={false}>
      <DialogContent
        className={`text-fg grid-rows-[auto_minmax(0,1fr)_auto] ${dialogShellClass("md")}`}
        data-mode={mode}
        data-testid="provider-detail-dialog"
        finalFocus={props.finalFocus}
        showCloseButton={false}
        unframed
      >
        <div className="flex flex-col">
          <ProviderDetailHeader
            draft={props.draft}
            mode={mode}
            onClose={isSaving ? undefined : () => onOpenChange(false)}
            provider={provider}
            proxyRoute={props.proxyRoute}
            statusProvider={props.liveEntry ?? provider}
          />
          {mode === "create" ? null : (
            <ProviderDetailTabs
              activeTab={isEditing ? "configure" : "overview"}
              onChange={handleTabChange}
              provider={props.liveEntry ?? provider}
            />
          )}
          {isEditing ? (
            <ProviderEditorToolbar provider={provider} tier={tier} onTierChange={setTier} />
          ) : null}
        </div>

        <ViewTransition default="none" update={VIEW_TRANSITION_CLASS.fade}>
          <EntityDialogBody className="flex flex-col" data-testid="provider-detail-body">
            <ProviderDetailNotices error={props.error} warnings={props.warnings} />
            <ProviderDetailContent
              draft={body.draft}
              mode={body.mode}
              onDraftChange={props.onDraftChange}
              onOpenProxy={props.onOpenProxy}
              onRefreshCatalog={props.onRefreshCatalog}
              onSwitchToEdit={onSwitchToEdit}
              provider={body.provider}
              proxyRoute={props.proxyRoute}
              tier={tier}
            />
          </EntityDialogBody>
        </ViewTransition>

        {isEditing ? (
          <ProviderEditFooter
            canSave={props.canSave}
            isCreate={mode === "create"}
            isSaving={isSaving}
            onCancel={mode === "create" ? () => onOpenChange(false) : onCancelEdit}
            onSave={props.onSave}
          />
        ) : (
          <ProviderInspectFooter
            isDeleting={props.isDeleting}
            onClose={() => onOpenChange(false)}
            onEdit={onSwitchToEdit}
            onRequestDelete={props.onRequestDelete}
            provider={provider}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function ProviderDetailHeader({
  mode,
  provider,
  statusProvider,
  proxyRoute,
  draft,
  onClose,
}: {
  mode: DetailMode;
  /** Edit baseline: names the provider while Configure is open. */
  provider: SettingsProviderEntry | null;
  /** Live entry, so a toggle made while editing updates the status at once. */
  statusProvider: SettingsProviderEntry | null;
  proxyRoute: ProviderDetailDialogProps["proxyRoute"];
  draft: ProviderDraft | null;
  onClose: (() => void) | undefined;
}) {
  const locale = useLocale();

  return (
    <EntityDialogHeader
      className="border-b-0 pb-3"
      description={headerDescription(mode, statusProvider, proxyRoute, locale)}
      // Create/edit titles already name the entity; only the bare-name inspect view needs the kind.
      eyebrow={mode === "inspect" ? m.settings_providers_provider({}, { locale }) : undefined}
      icon={Settings2}
      onClose={onClose}
      title={
        <span data-testid="provider-detail-title">
          {headerTitle(mode, provider, draft, locale)}
        </span>
      }
    />
  );
}

function headerDescription(
  mode: DetailMode,
  provider: SettingsProviderEntry | null,
  proxyRoute: ProviderDetailDialogProps["proxyRoute"],
  locale: Locale = getLocale()
): ReactNode {
  if (mode === "create")
    return m.settings_providers_connect_an_agent_app_to_compozyos({}, { locale });
  if (!provider) return undefined;
  return (
    <ProviderHeaderStatus
      isDefault={provider.default}
      state={proxyRoute?.state ?? getProviderStateView(provider, locale)}
    />
  );
}

const DETAIL_TABS = (locale: Locale) =>
  [
    {
      value: "overview",
      get label() {
        return m.settings_providers_overview({}, { locale });
      },
      testId: "provider-detail-tab-overview",
    },
    {
      value: "configure",
      get label() {
        return m.settings_providers_configure({}, { locale });
      },
      testId: "provider-detail-tab-configure",
    },
  ] satisfies { value: DetailTab; label: string; testId: string }[];

function ProviderDetailTabs({
  activeTab,
  onChange,
  provider,
}: {
  activeTab: DetailTab;
  onChange: (next: DetailTab) => void;
  provider: SettingsProviderEntry | null;
}) {
  const locale = useLocale();

  return (
    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 border-b border-line px-5 pb-2">
      <LaneTabs<DetailTab>
        ariaLabel={m.settings_providers_provider_detail_sections({}, { locale })}
        items={DETAIL_TABS(locale)}
        onChange={onChange}
        value={activeTab}
      />
      {provider ? (
        <ProviderEnabledSwitch
          data-testid="provider-detail-enabled"
          provider={provider}
          showLabel
        />
      ) : null}
    </div>
  );
}

function ProviderEditorToolbar({
  provider,
  tier,
  onTierChange,
}: {
  provider: SettingsProviderEntry | null;
  tier: EntityMode;
  onTierChange: (tier: EntityMode) => void;
}) {
  return (
    <EntityModeToolbar
      mode={tier}
      onModeChange={onTierChange}
      testIdPrefix="settings-providers-editor"
      trailing={
        provider && tier === "advanced" ? (
          <SettingsSourceBadge
            data-testid="settings-providers-editor-source"
            shadowed={provider.source_metadata.shadowed_sources ?? []}
            source={provider.source_metadata.effective_source}
          />
        ) : null
      }
    />
  );
}

function ProviderDetailNotices({
  error,
  warnings,
}: {
  error: string | null;
  warnings: string[] | undefined;
}) {
  if (error) {
    return (
      <Alert data-testid="provider-detail-error" variant="destructive">
        <AlertDescription>{error}</AlertDescription>
      </Alert>
    );
  }
  if (!warnings || warnings.length === 0) return null;
  return (
    <Alert data-testid="provider-detail-warnings" variant="warning">
      <AlertDescription>
        <ul className="flex flex-col gap-1">
          {warnings.map(warning => (
            <li key={warning}>{warning}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  );
}

function ProviderDetailContent({
  mode,
  provider,
  draft,
  tier,
  onDraftChange,
  onSwitchToEdit,
  onRefreshCatalog,
  proxyRoute,
  onOpenProxy,
}: {
  mode: DetailMode;
  provider: SettingsProviderEntry | null;
  draft: ProviderDraft | null;
  tier: EntityMode;
  onDraftChange: ProviderDetailDialogProps["onDraftChange"];
  onSwitchToEdit: () => void;
  onRefreshCatalog: () => void;
} & Pick<ProviderDetailDialogProps, "proxyRoute" | "onOpenProxy">) {
  if (mode === "inspect") {
    if (!provider) return null;
    return (
      <ProviderInspectView
        onAction={onSwitchToEdit}
        onOpenProxy={onOpenProxy}
        onRefreshCatalog={onRefreshCatalog}
        provider={provider}
        proxyRoute={proxyRoute}
      />
    );
  }
  if (!draft) return null;
  return (
    <ProviderEditForm
      draft={draft}
      entry={provider}
      mode={mode}
      onChange={onDraftChange}
      tier={tier}
    />
  );
}

function ProviderEditFooter({
  isCreate,
  isSaving,
  canSave,
  onCancel,
  onSave,
}: {
  isCreate: boolean;
  isSaving: boolean;
  canSave: boolean;
  onCancel: () => void;
  onSave: () => void;
}) {
  const locale = useLocale();

  const saveLabel = isCreate
    ? m.settings_providers_create_provider({}, { locale })
    : m.settings_providers_save_provider({}, { locale });
  return (
    <EntityDialogFooter
      cancelDisabled={isSaving}
      cancelTestId="provider-detail-cancel"
      hint={
        isCreate
          ? m.settings_providers_key_fields_depend_on_who_handles_sign_in({}, { locale })
          : m.settings_providers_saved_keys_stay_as_they_are_unless_you({}, { locale })
      }
      isSaving={isSaving}
      onCancel={onCancel}
      onPrimary={onSave}
      primaryDisabled={!canSave}
      primaryIcon={Save}
      primaryLabel={isSaving ? m.settings_providers_saving({}, { locale }) : saveLabel}
      primaryTestId="provider-detail-save"
    />
  );
}

function ProviderInspectFooter({
  provider,
  isDeleting,
  onClose,
  onEdit,
  onRequestDelete,
}: {
  provider: SettingsProviderEntry | null;
  isDeleting: boolean;
  onClose: () => void;
  onEdit: () => void;
  onRequestDelete: () => void;
}) {
  const locale = useLocale();

  const deletable = Boolean(
    provider && provider.source_metadata.effective_source.kind !== "builtin-provider"
  );
  return (
    <EntityDialogFooter
      cancelLabel={m.settings_providers_close({}, { locale })}
      cancelTestId="provider-detail-close"
      hint={
        deletable ? (
          <Button
            data-testid="provider-detail-delete"
            disabled={isDeleting}
            onClick={onRequestDelete}
            size="sm"
            type="button"
            variant="ghost"
          >
            <Trash2 aria-hidden="true" />
            {provider?.fallback
              ? m.settings_providers_reset_to_default({}, { locale })
              : m.settings_providers_delete_provider({}, { locale })}
          </Button>
        ) : undefined
      }
      onCancel={onClose}
      onPrimary={onEdit}
      primaryDisabled={isDeleting}
      primaryIcon={Pencil}
      primaryLabel={m.settings_providers_edit_settings({}, { locale })}
      primaryTestId="provider-detail-edit"
    />
  );
}

function headerTitle(
  mode: DetailMode,
  provider: SettingsProviderEntry | null,
  draft: ProviderDraft | null,
  locale: Locale = getLocale()
): string {
  if (mode === "create") return m.settings_providers_create_provider({}, { locale });
  const name = provider?.settings.display_name?.trim() || provider?.name || draft?.name || "";
  return mode === "edit" ? m.settings_providers_edit_name({ name }, { locale }) : name;
}

function ProviderHeaderStatus({
  isDefault,
  state,
}: {
  isDefault: boolean;
  state: ProviderStateView | null;
}) {
  const locale = useLocale();

  if (!isDefault && !state) return null;
  return (
    <span className="flex flex-wrap items-center gap-2" data-testid="provider-detail-status">
      {state ? (
        <Pill form="plain" tone={state.label === "installed" ? "success" : state.tone}>
          <Pill.Dot />
          {state.display}
        </Pill>
      ) : null}
      {isDefault ? (
        <Pill tone="neutral">{m.settings_providers_default({}, { locale })}</Pill>
      ) : null}
    </span>
  );
}
