import { useState, useTransition } from "react";
import {
  Alert,
  AlertDescription,
  Button,
  ConfirmDialog,
  FiltersWithSearch,
  ListingPage,
  ListingToolbar,
  MonoId,
  Spinner,
  useTopbarSlot,
  type FilterFieldsConfig,
} from "@compozy/ui";
import { KeyRound, ListFilter, Plus, RefreshCw, ShieldCheck, Trash2 } from "@compozy/ui/icons";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { VaultEditor } from "@/systems/vault/components/vault-editor";
import { VaultSecretSheet } from "@/systems/vault/components/vault-secret-sheet";
import { VaultSecretsList } from "@/systems/vault/components/vault-secrets-list";
import { VaultSecurityNote } from "@/systems/vault/components/vault-security-note";
import type { VaultDraft } from "@/systems/vault/hooks/vault-page-logic";
import { normalizeVaultRef } from "@/systems/vault/lib/normalize-vault-ref";
import { vaultSecretTitle } from "@/systems/vault/lib/vault-secret-title";
import { VAULT_NAMESPACES, type VaultSecret } from "@/systems/vault/types";
import { Desk } from "./desk";
import { useVaultPreview, type VaultFilters } from "./hooks/use-vault-preview";
import { visit, type Scene } from "./navigation";

export function BrowserVault(props: Scene) {
  return (
    <Desk active="vault">
      <OsWindowSurface
        className="min-w-0"
        title="Vault"
        glyph={<KeyRound className="size-4" />}
        onClose={() => visit("settings")}
      >
        <VaultContent {...props} />
      </OsWindowSurface>
    </Desk>
  );
}

// Production filters use the daemon namespace list. Keep the preview namespace local.
const fields: FilterFieldsConfig<string> = [
  {
    key: "namespace",
    label: "Namespace",
    type: "select",
    options: [...VAULT_NAMESPACES, "browser"].map(value => ({ value, label: value })),
  },
];

function VaultToolbar({
  filters,
  onChange,
}: {
  filters: VaultFilters;
  onChange: (value: VaultFilters) => void;
}) {
  const { namespace, query, view } = filters;
  const chip = {
    id: "vault-filter-namespace",
    field: "namespace",
    operator: "is",
    values: [namespace],
  };
  return (
    <ListingToolbar>
      <ListingToolbar.Leading>
        <ListingToolbar.Search
          placeholder="Search secrets"
          aria-label="Search secrets"
          value={query}
          onChange={value => onChange({ ...filters, query: value })}
        />
        <ListingToolbar.Filters>
          <FiltersWithSearch<string>
            fields={fields}
            filters={namespace === "all" ? [] : [chip]}
            allowMultiple={false}
            size="sm"
            onChange={next => onChange({ ...filters, namespace: next[0]?.values[0] ?? "all" })}
            trigger={
              <Button aria-label="Add filter" size="sm" variant="ghost">
                <ListFilter />
                Filter
              </Button>
            }
          />
        </ListingToolbar.Filters>
      </ListingToolbar.Leading>
      <ListingToolbar.Trailing>
        <ListingToolbar.ViewToggle
          value={view}
          onChange={value => onChange({ ...filters, view: value })}
        />
      </ListingToolbar.Trailing>
    </ListingToolbar>
  );
}

function VaultActions({ onRefresh, onCreate }: { onRefresh: () => void; onCreate?: () => void }) {
  const [refreshing, startRefresh] = useTransition();
  return (
    <div className="flex items-center gap-2">
      <Button
        variant="ghost"
        size="sm"
        disabled={refreshing}
        onClick={() =>
          startRefresh(async () => {
            await new Promise(resolve => window.setTimeout(resolve, 450));
            onRefresh();
          })
        }
      >
        {refreshing ? <Spinner className="size-3.5" /> : <RefreshCw />}
        Refresh
      </Button>
      {onCreate && (
        <Button variant="secondary" size="sm" onClick={onCreate}>
          <Plus />
          New secret
        </Button>
      )}
    </div>
  );
}

function VaultContent(props: Scene) {
  const page = useVaultPreview(props);
  const { filters, secrets, secret, loading, create } = page;
  const { namespace, query, view } = filters;
  useTopbarSlot({
    glyph: <KeyRound />,
    crumb: "Vault",
    count: loading ? undefined : secrets.length,
    actions: <VaultActions onRefresh={page.refresh} onCreate={create} />,
    toolbar: <VaultToolbar filters={filters} onChange={page.setFilters} />,
  });
  return (
    <ListingPage bodyClassName="min-w-0">
      <div className="flex min-w-0 flex-wrap items-baseline justify-between gap-x-4">
        <VaultSecurityNote />
        {namespace === "browser" && !props.viewer && (
          <Button variant="ghost" size="sm" onClick={() => visit("settings", "policy")}>
            <ShieldCheck />
            Configure origin policy
          </Button>
        )}
      </div>
      <VaultSecretsList
        secrets={secrets}
        view={view}
        isLoading={loading}
        selectedRef={secret?.ref}
        emptyTitle={emptyTitle(query, namespace)}
        emptyDescription={query ? "Try a different name." : "This namespace has no saved secrets."}
        emptyAction={<EmptyAction query={query} onCreate={create} onClear={page.clear} />}
        onSelect={props.viewer ? undefined : page.inspect}
        onDelete={props.viewer ? undefined : page.requestDelete}
      />
      {secret && (
        <InspectSecret
          key={secret.ref}
          secret={secret}
          close={page.closeSheet}
          onDelete={page.requestDelete}
          onReplace={page.replace}
        />
      )}
      {page.draft && (
        <SecretEditor
          draft={page.draft}
          inventory={page.inventory}
          setDraft={page.setDraft}
          onSave={page.save}
        />
      )}
      <DeleteSecret deleting={page.deleting} close={page.closeDelete} onDelete={page.remove} />
    </ListingPage>
  );
}

function emptyTitle(query: string, namespace: string) {
  if (query) return "No matching secrets";
  return namespace === "browser" ? "No browser secrets" : "No secrets";
}

function EmptyAction({
  query,
  onCreate,
  onClear,
}: {
  query: string;
  onCreate?: () => void;
  onClear: () => void;
}) {
  if (query)
    return (
      <Button size="sm" variant="secondary" onClick={onClear}>
        Clear search
      </Button>
    );
  return onCreate ? (
    <Button size="sm" onClick={onCreate}>
      <Plus />
      New secret
    </Button>
  ) : null;
}

function InspectSecret({
  secret,
  close,
  onDelete,
  onReplace,
}: {
  secret: VaultSecret;
  close: () => void;
  onDelete: (secret: VaultSecret) => void;
  onReplace: () => void;
}) {
  const [replacement, setReplacement] = useState("");
  return (
    <VaultSecretSheet
      open
      secret={secret}
      replaceValue={replacement}
      replaceIsValid={!!replacement}
      replaceError={null}
      replaceIsPending={false}
      deleteIsDisabled={false}
      onOpenChange={next => !next && close()}
      onReplaceValueChange={setReplacement}
      onReplace={onReplace}
      onRequestDelete={onDelete}
    />
  );
}

function SecretEditor({
  draft,
  inventory,
  setDraft,
  onSave,
}: {
  draft: VaultDraft;
  inventory: VaultSecret[];
  setDraft: (draft: VaultDraft | null) => void;
  onSave: (name: string) => void;
}) {
  const name = normalizeVaultRef(draft.ref);
  const exists = inventory.some(item => item.ref === name);
  const validName = /^vault:browser\/[a-z0-9][a-z0-9_./-]*$/i.test(name) && !name.includes("..");

  return (
    <VaultEditor
      editor={{ mode: "create", draft }}
      nameHelp="Use vault:browser/<name> for browser credentials."
      policyNotice={
        name.startsWith("vault:browser/") && (
          <Alert>
            <ShieldCheck />
            <AlertDescription>
              Use vault:browser/&lt;name&gt;. Approve each origin in Browser settings before the
              first fill.
            </AlertDescription>
          </Alert>
        )
      }
      isSaving={false}
      refExists={exists}
      error={
        name && name !== "vault:browser/" && !validName && !exists
          ? "Enter a browser secret name."
          : null
      }
      canSave={
        (validName || exists) && !!draft.secretValue && (!exists || draft.overwriteConfirmed)
      }
      onChange={update => setDraft(update(draft))}
      onClose={() => setDraft(null)}
      onSave={() => onSave(name)}
    />
  );
}

function DeleteSecret({
  deleting,
  close,
  onDelete,
}: {
  deleting: string;
  close: () => void;
  onDelete: () => void;
}) {
  const title = vaultSecretTitle(deleting);
  return (
    <ConfirmDialog
      open={!!deleting}
      title={title ? "Delete " + title + "?" : "Delete secret?"}
      description={
        <span className="flex flex-col gap-1">
          <span>Anything that uses {title} stops working.</span>
          <MonoId preserveCase value={deleting} />
        </span>
      }
      cancelLabel="Cancel"
      confirmLabel="Delete secret"
      tone="destructive"
      confirmIcon={Trash2}
      confirmTyping={title}
      onOpenChange={next => !next && close()}
      onConfirm={onDelete}
    />
  );
}
