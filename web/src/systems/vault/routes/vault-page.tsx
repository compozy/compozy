import * as m from "@compozy/i18n/messages/vault";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, KeyRound, Plus, RefreshCw, Trash2 } from "@compozy/ui/icons";

import {
  Button,
  ConfirmDialog,
  Empty,
  ListingPage,
  ListingToolbar,
  MonoId,
  Spinner,
  TopbarAction,
  useTopbarSlot,
} from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { OnePasswordView } from "@/systems/credentials";

import { useVaultPage } from "../hooks/use-vault-page";
import { vaultSecretTitle } from "../lib/vault-secret-title";
import type { VaultRouteSearch } from "../lib/vault-route-search";
import { VaultEditor } from "../components/vault-editor";
import { VaultListFilters } from "../components/vault-list-filters";
import { VaultSecretSheet } from "../components/vault-secret-sheet";
import { VaultSecretsList } from "../components/vault-secrets-list";
import { VaultSecurityNote } from "../components/vault-security-note";
import { VaultTabSwitch } from "../components/vault-tab-switch";
import type { VaultSecret } from "../types";

type VaultPageModel = ReturnType<typeof useVaultPage>;

export function VaultPage({ search = {} }: { search?: VaultRouteSearch }) {
  const locale = useLocale();

  const page = useVaultPage(search);
  const onePassword = page.tab === "1password";

  useTopbarSlot({
    glyph: <KeyRound />,
    count: onePassword ? undefined : vaultHeadCount(page),
    crumb: m.vault_vault({}, { locale }),
    actions: onePassword ? undefined : <VaultTopbarActions page={page} />,
    // Search, namespace and view are static controls: they stay put while the list loads.
    toolbar: <VaultListingToolbar page={page} />,
  });

  if (onePassword)
    return (
      <ListingPage data-testid="vault-shell">
        <OnePasswordView computerId={LOCAL_COMPUTER_ID} />
      </ListingPage>
    );
  return (
    <ListingPage data-testid="vault-shell">
      <VaultSecurityNote browser={page.namespace === "browser"} />

      <VaultPageContent page={page} />

      <VaultSecretSheet
        deleteIsDisabled={page.replaceIsPending}
        onOpenChange={open => {
          if (!open) page.closeInspect();
        }}
        onReplace={page.replaceSecret}
        onReplaceValueChange={page.setReplaceValue}
        onRequestDelete={page.openDelete}
        open={page.selectedSecret !== null}
        replaceError={page.replaceError}
        replaceIsPending={page.replaceIsPending}
        replaceIsValid={page.replaceIsValid}
        replaceValue={page.replaceValue}
        secret={page.selectedSecret}
      />

      <VaultEditor
        canSave={page.editorIsValid}
        editor={page.editor}
        error={page.editorError}
        isSaving={page.editorIsSaving}
        onChange={page.updateDraft}
        onClose={page.closeEditor}
        onSave={page.saveEditor}
        refExists={page.editorRefExists}
      />

      <VaultDeleteDialog
        error={page.deleteError}
        isDeleting={page.deleteIsPending}
        onClose={page.closeDelete}
        onConfirm={page.confirmDelete}
        target={page.deleteTarget.mode === "open" ? page.deleteTarget.secret : null}
      />
    </ListingPage>
  );
}

/** The first read is pending or failed: there is no count yet, and a 0 would mean an empty vault. */
function vaultHeadCount(page: VaultPageModel): number | undefined {
  if (page.isLoading) return undefined;
  if (page.queryError && page.secrets.length === 0) return undefined;
  return page.counts.total;
}

function VaultRefreshIcon({ isRefetching }: { isRefetching: boolean }) {
  return isRefetching ? <Spinner className="size-3.5" /> : <RefreshCw />;
}

function VaultTopbarActions({ page }: { page: VaultPageModel }) {
  const locale = useLocale();

  return (
    <div className="flex items-center gap-2" data-testid="vault-topbar-actions">
      <TopbarAction
        data-testid="vault-page-refresh"
        disabled={page.isRefetching}
        icon={<VaultRefreshIcon isRefetching={page.isRefetching} />}
        label={m.vault_refresh({}, { locale })}
        onClick={() => void page.refetch()}
        type="button"
        variant="ghost"
      />
      <Button
        data-testid="vault-page-create"
        onClick={page.openCreate}
        size="sm"
        type="button"
        variant="secondary"
      >
        <Plus />
        {m.vault_new_secret({}, { locale })}
      </Button>
    </div>
  );
}

function VaultListingToolbar({ page }: { page: VaultPageModel }) {
  const locale = useLocale();

  const tabs = page.hasOnePassword ? (
    <VaultTabSwitch onChange={page.setTab} tab={page.tab} />
  ) : null;
  if (page.tab === "1password")
    return (
      <ListingToolbar>
        <ListingToolbar.Leading>{tabs}</ListingToolbar.Leading>
      </ListingToolbar>
    );
  return (
    <ListingToolbar>
      <ListingToolbar.Leading>
        {tabs}
        <ListingToolbar.Search
          aria-label={m.vault_search_secrets({}, { locale })}
          data-testid="vault-page-prefix"
          onChange={page.setPrefix}
          placeholder={m.vault_search_secrets({}, { locale })}
          value={page.prefix}
        />
        <ListingToolbar.Filters>
          <VaultListFilters namespace={page.namespace} onNamespaceChange={page.setNamespace} />
        </ListingToolbar.Filters>
      </ListingToolbar.Leading>
      <ListingToolbar.Trailing>
        <ListingToolbar.ViewToggle onChange={page.setView} value={page.view} />
      </ListingToolbar.Trailing>
    </ListingToolbar>
  );
}

/** Deep-link failure wins, then a blocking list error, then the list itself. */
function VaultPageContent({ page }: { page: VaultPageModel }) {
  const locale = useLocale();

  if (page.selectionError) {
    return (
      <Empty
        data-testid="vault-page-selection-error"
        description={m.vault_the_requested_secret_was_deleted_or_is_unavailable({}, { locale })}
        icon={AlertCircle}
        title={page.selectionError}
      />
    );
  }
  if (page.queryError && page.secrets.length === 0) {
    return (
      <Empty
        action={
          <Button
            data-testid="vault-page-error-retry"
            disabled={page.isRefetching}
            onClick={() => void page.refetch()}
            size="sm"
            type="button"
            variant="secondary"
          >
            <VaultRefreshIcon isRefetching={page.isRefetching} />
            {m.vault_retry({}, { locale })}
          </Button>
        }
        data-testid="vault-page-error"
        description={page.queryError}
        icon={AlertCircle}
        title={m.vault_couldnt_load_your_secrets({}, { locale })}
      />
    );
  }
  return (
    <VaultSecretsList
      data-testid="vault-page-list"
      emptyAction={
        <Button
          data-testid="vault-page-empty-create"
          onClick={page.openCreate}
          size="sm"
          type="button"
        >
          <Plus />
          {m.vault_new_secret({}, { locale })}
        </Button>
      }
      namespace={page.namespace}
      error={page.queryError ? new Error(page.queryError) : null}
      isLoading={page.isLoading}
      onDelete={page.openDelete}
      onSelect={page.openInspect}
      secrets={page.secrets}
      selectedRef={page.selectedSecret?.ref ?? null}
      view={page.view}
    />
  );
}

interface VaultDeleteDialogProps {
  target: VaultSecret | null;
  error: string | null;
  isDeleting: boolean;
  onClose: () => void;
  onConfirm: () => void;
}

function isSessionScopedVaultRef(ref: string): boolean {
  return ref.startsWith("vault:sessions/");
}

function VaultDeleteDialog({
  target,
  error,
  isDeleting,
  onClose,
  onConfirm,
}: VaultDeleteDialogProps) {
  const locale = useLocale();

  const sessionScope = target ? isSessionScopedVaultRef(target.ref) : false;
  const title = target ? vaultSecretTitle(target.ref) : "";
  const confirmTypingValue = target && !sessionScope ? title : undefined;
  return (
    <ConfirmDialog
      open={target !== null}
      title={
        title
          ? m.vault_delete_title_9({ title }, { locale })
          : m.vault_delete_secret({}, { locale })
      }
      description={
        target ? (
          <span className="flex flex-col gap-1">
            <span>
              {m.vault_anything_that_uses({}, { locale })}
              {title}
              {m.vault_stops_working({}, { locale })}
            </span>
            <MonoId preserveCase value={target.ref} />
          </span>
        ) : null
      }
      error={error}
      isPending={isDeleting}
      cancelLabel={m.vault_cancel({}, { locale })}
      confirmLabel={m.vault_delete_secret_9({}, { locale })}
      confirmIcon={Trash2}
      confirmTyping={confirmTypingValue}
      contentProps={{
        "data-testid": "settings-vault-delete",
        "data-scope": sessionScope ? "session" : "cross",
      }}
      descriptionProps={{ "data-testid": "settings-vault-delete-description" }}
      errorProps={{ "data-testid": "settings-vault-delete-error" }}
      cancelButtonProps={{
        "data-testid": "settings-vault-delete-cancel",
        disabled: isDeleting,
      }}
      confirmButtonProps={{
        "data-testid": "settings-vault-delete-confirm",
      }}
      confirmInputProps={{ "data-testid": "settings-vault-delete-confirm-typing" }}
      onConfirm={onConfirm}
      onOpenChange={next => {
        if (!next) onClose();
      }}
    />
  );
}
