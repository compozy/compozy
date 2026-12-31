import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Check, Database, Plus, SearchX, Trash2, X } from "@compozy/ui/icons";
import { useEffect, useEffectEvent, useRef } from "react";

import { Alert, AlertAction, AlertDescription, Button, ConfirmDialog, Empty } from "@compozy/ui";

import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { useCreateProviderFocusRestore } from "@/hooks/routes/use-create-provider-focus-restore";
import {
  useSettingsProvidersPage,
  type ProviderLastAction,
} from "@/systems/settings/hooks/use-settings-providers-page";
import {
  DisabledProvidersGroup,
  ProviderAdaptersGroup,
  ProviderCard,
  ProviderCardGrid,
  ProviderDetailDialog,
  ProviderProxyGroup,
  ProvidersToolbar,
  SettingsPageFrame,
  SettingsPageState,
  useSettingsTopbar,
  type ProviderProxyTarget,
  type SettingsProviderEntry,
} from "@/systems/settings";

export interface ProvidersSettingsPageProps {
  /** The part of the Provider proxy group that a link opened this page on. */
  proxyTarget?: ProviderProxyTarget;
  onProxyTargetShown?: () => void;
}

export function ProvidersSettingsPage({
  proxyTarget,
  onProxyTargetShown,
}: ProvidersSettingsPageProps = {}) {
  const locale = useLocale();

  const page = useSettingsProvidersPage();
  const proxyGroupRef = useRef<HTMLDivElement>(null);
  const revealProxy = () => {
    proxyGroupRef.current?.scrollIntoView({ block: "start" });
    proxyGroupRef.current?.focus({ preventScroll: true });
  };
  const createProviderButtonRef = useCreateProviderFocusRestore(page.inspector.mode);
  // The action holds its place in the head while the list loads, so it does not pop in.
  useSettingsTopbar({
    actions: page.error ? undefined : (
      <Button
        data-testid="settings-page-providers-create"
        disabled={page.isLoading || !page.envelope}
        onClick={page.openCreate}
        ref={createProviderButtonRef}
        size="sm"
        type="button"
        variant="secondary"
      >
        <Plus aria-hidden="true" />
        {m.web_routes_new_provider({}, { locale })}
      </Button>
    ),
  });

  if (page.isLoading) {
    return <SettingsPageState slug="providers" state="loading" />;
  }

  if (page.error || !page.envelope) {
    return (
      <SettingsPageState error={page.error} onRetry={page.retry} slug="providers" state="error" />
    );
  }

  return (
    <SettingsPageFrame
      meta={providerCountMeta(page.counts, locale)}
      restart={page.restart}
      slug="providers"
      width="wide"
    >
      {page.lastAction ? (
        <LastActionAlert action={page.lastAction} onDismiss={page.dismissLastAction} />
      ) : null}

      <ProvidersCatalog onOpenProxy={revealProxy} page={page} />

      <ProviderAdaptersGroup />

      <ProviderProxyGroup
        onReveal={revealProxy}
        onTargetShown={onProxyTargetShown}
        providers={page.providers}
        readOnly={isHostedBrowserMode()}
        ref={proxyGroupRef}
        target={proxyTarget}
      />

      <ProvidersInspector onOpenProxy={revealProxy} page={page} />

      <ProviderDeleteDialog
        target={page.deleteTarget.mode === "open" ? page.deleteTarget.entry : null}
        error={page.deleteError}
        isDeleting={page.deleteIsPending}
        onClose={page.closeDelete}
        onConfirm={page.confirmDelete}
      />
    </SettingsPageFrame>
  );
}

type ProvidersPage = ReturnType<typeof useSettingsProvidersPage>;

function providerCountMeta(counts: ProvidersPage["counts"], locale: Locale) {
  const disabled =
    counts.disabled > 0
      ? [
          {
            key: "disabled",
            content: (
              <span data-testid="settings-page-providers-disabled">
                {(counts.disabled === 1
                  ? m.web_routes_providers_disabled_one
                  : m.web_routes_providers_disabled_many)(
                  { count: counts.disabled.toLocaleString(locale) },
                  { locale }
                )}
              </span>
            ),
          },
        ]
      : [];
  return [
    {
      key: "ready",
      content: (
        <span data-testid="settings-page-providers-ready">
          {(counts.installed === 1
            ? m.web_routes_providers_ready_one
            : m.web_routes_providers_ready_many)(
            { count: counts.installed.toLocaleString(locale) },
            { locale }
          )}
        </span>
      ),
    },
    {
      key: "setup",
      content: (
        <span data-testid="settings-page-providers-needs-setup">
          {(counts.needsSetup === 1
            ? m.web_routes_providers_needs_setup_one
            : m.web_routes_providers_needs_setup_many)(
            { count: counts.needsSetup.toLocaleString(locale) },
            { locale }
          )}
        </span>
      ),
    },
    {
      key: "missing",
      content: (
        <span data-testid="settings-page-providers-missing">
          {(counts.binaryMissing === 1
            ? m.web_routes_providers_not_installed_one
            : m.web_routes_providers_not_installed_many)(
            { count: counts.binaryMissing.toLocaleString(locale) },
            { locale }
          )}
        </span>
      ),
    },
    ...disabled,
  ];
}

function ProvidersCatalog({ page, onOpenProxy }: { page: ProvidersPage; onOpenProxy: () => void }) {
  const locale = useLocale();

  if (page.providers.length === 0) {
    return (
      <Empty
        data-testid="settings-page-providers-empty"
        description={m.web_routes_add_one_to_start_sessions({}, { locale })}
        icon={Database}
        title={m.web_routes_no_providers_yet({}, { locale })}
      />
    );
  }
  return (
    <>
      <ProvidersToolbar
        nameQuery={page.filters.nameQuery}
        onNameQueryChange={page.setNameQuery}
        onStatusChange={page.setStatusFilter}
        statusFilter={page.filters.statusFilter}
      />
      {page.filteredProviders.length === 0 && page.disabledProviders.length === 0 ? (
        <Empty
          action={
            <Button
              onClick={() => {
                page.setNameQuery("");
                page.setStatusFilter(null);
              }}
              size="sm"
              type="button"
              variant="secondary"
            >
              {m.web_routes_clear_filters({}, { locale })}
            </Button>
          }
          data-testid="settings-page-providers-empty-filtered"
          description={m.web_routes_try_a_different_search_or_status({}, { locale })}
          framed
          icon={SearchX}
          title={m.web_routes_no_providers_match({}, { locale })}
        />
      ) : (
        <>
          {page.filteredProviders.length > 0 ? (
            <ProviderCardGrid data-testid="settings-page-providers-list">
              {page.filteredProviders.map(provider => (
                <ProviderCard
                  key={provider.name}
                  onOpen={page.openInspect}
                  onOpenProxy={onOpenProxy}
                  provider={provider}
                  proxyRoute={page.proxyRouteOf(provider)}
                />
              ))}
            </ProviderCardGrid>
          ) : null}
          <DisabledProvidersGroup onOpen={page.openInspect} providers={page.disabledProviders} />
        </>
      )}
    </>
  );
}

function ProvidersInspector({
  page,
  onOpenProxy,
}: {
  page: ProvidersPage;
  /** Shows the Provider proxy group and moves focus to it. */
  onOpenProxy: () => void;
}) {
  const leavesForProxy = useRef(false);
  const { inspector } = page;
  const closed = inspector.mode === "closed";
  const openProxy = useEffectEvent(onOpenProxy);
  // The dialog cannot give focus to the group: it moves on to the first control inside it. So the
  // dialog leaves focus alone, and the group takes it when the dialog is gone.
  useEffect(() => {
    if (!closed || !leavesForProxy.current) return;
    leavesForProxy.current = false;
    openProxy();
  }, [closed]);
  const inspectorEntry =
    inspector.mode === "inspect" || inspector.mode === "edit" ? inspector.entry : null;
  const inspectorDraft =
    inspector.mode === "edit" || inspector.mode === "create" ? inspector.draft : null;

  const liveEntry = page.providers.find(provider => provider.name === inspectorEntry?.name) ?? null;

  return (
    <ProviderDetailDialog
      finalFocus={() => !leavesForProxy.current}
      onOpenProxy={() => {
        leavesForProxy.current = true;
        page.closeInspector();
      }}
      proxyRoute={liveEntry ? page.proxyRouteOf(liveEntry) : null}
      open={!closed}
      mode={inspector.mode === "closed" ? "inspect" : inspector.mode}
      entry={inspectorEntry}
      liveEntry={liveEntry}
      draft={inspectorDraft}
      error={page.inspectorError}
      warnings={page.inspectorWarnings}
      canSave={page.inspectorIsValid}
      isSaving={page.inspectorIsSaving}
      isDeleting={page.deleteIsPending}
      onOpenChange={next => {
        if (!next) page.closeInspector();
      }}
      onDraftChange={page.updateDraft}
      onSwitchToEdit={page.switchToEdit}
      onCancelEdit={page.cancelEdit}
      onSave={page.saveInspector}
      onRequestDelete={() => {
        if (inspectorEntry) page.openDelete(inspectorEntry);
      }}
      onRefreshCatalog={() => undefined}
    />
  );
}

function ProviderDeleteDialog({
  target,
  error,
  isDeleting,
  onClose,
  onConfirm,
}: {
  target: SettingsProviderEntry | null;
  error: string | null;
  isDeleting: boolean;
  onClose: () => void;
  onConfirm: () => void;
}) {
  const locale = useLocale();

  const open = Boolean(target);
  const fallback = target?.fallback ?? null;
  const name = target ? providerDisplayName(target) : "";

  return (
    <ConfirmDialog
      open={open}
      title={
        !target
          ? m.web_routes_delete_provider({}, { locale })
          : fallback
            ? m.web_routes_reset_name({ name }, { locale })
            : m.web_routes_delete_provider_name({ name }, { locale })
      }
      description={
        target
          ? fallback
            ? m.web_routes_your_changes_to_this_provider_are_removed({}, { locale })
            : m.web_routes_this_removes_the_provider_from_your_settings({}, { locale })
          : null
      }
      note={
        fallback ? (
          <div className="flex flex-col gap-1" data-testid="settings-providers-delete-builtin">
            <span className="font-medium">{m.web_routes_it_stays_available({}, { locale })}</span>
            <span>
              {m.web_routes_the_provider_goes_back_to_the_setup_compozyos({}, { locale })}
            </span>
          </div>
        ) : null
      }
      error={error}
      isPending={isDeleting}
      cancelLabel={m.web_routes_cancel({}, { locale })}
      confirmLabel={
        fallback
          ? m.web_routes_reset_to_default({}, { locale })
          : m.web_routes_delete_provider({}, { locale })
      }
      confirmIcon={Trash2}
      contentProps={{ "data-testid": "settings-providers-delete" }}
      titleProps={{ "data-testid": "settings-providers-delete-title" }}
      noteProps={{ "data-testid": "settings-providers-delete-fallback" }}
      errorProps={{ "data-testid": "settings-providers-delete-error" }}
      cancelButtonProps={{
        "data-testid": "settings-providers-delete-cancel",
        disabled: isDeleting,
      }}
      confirmButtonProps={{
        "data-testid": "settings-providers-delete-confirm",
      }}
      onConfirm={onConfirm}
      onOpenChange={next => {
        if (!next) onClose();
      }}
    />
  );
}

function LastActionAlert({
  action,
  onDismiss,
}: {
  action: ProviderLastAction;
  onDismiss: () => void;
}) {
  const locale = useLocale();

  const isSaved = action.kind === "saved";
  const restartBadge = action.result.restart_required
    ? m.web_routes_restart_required_to_apply({}, { locale })
    : m.web_routes_applied_immediately({}, { locale });

  const message = isSaved
    ? m.web_routes_saved_provider_name_restart_badge(
        { name: action.name, restart_badge: restartBadge },
        { locale }
      )
    : action.hadFallback
      ? m.web_routes_reset_name_to_its_default_setup_restart_badge(
          { name: action.name, restart_badge: restartBadge },
          { locale }
        )
      : m.web_routes_deleted_provider_name_restart_badge(
          { name: action.name, restart_badge: restartBadge },
          { locale }
        );

  return (
    <Alert
      variant={isSaved ? "success" : "info"}
      role="status"
      data-testid="settings-page-providers-action-result"
      data-kind={action.kind}
    >
      <Check aria-hidden="true" className="size-3" />
      <AlertDescription className="text-form-hint">{message}</AlertDescription>
      <AlertAction>
        <Button
          aria-label={m.web_routes_dismiss({}, { locale })}
          type="button"
          variant="quiet"
          size="icon-sm"
          onClick={onDismiss}
          data-testid="settings-page-providers-action-result-dismiss"
        >
          <X aria-hidden="true" />
        </Button>
      </AlertAction>
    </Alert>
  );
}

function providerDisplayName(entry: SettingsProviderEntry): string {
  return entry.settings.display_name?.trim() || entry.name;
}
