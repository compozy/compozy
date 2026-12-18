import { useState, type ReactNode } from "react";
import {
  Alert,
  AlertDescription,
  Button,
  ConfirmDialog,
  ListingPage,
  ListingToolbar,
  NativeSelect,
  useTopbarSlot,
  type ListingViewMode,
} from "@compozy/ui";
import { KeyRound, Plus, ShieldCheck } from "@compozy/ui/icons";
import { secretRef } from "@/systems/browser/mocks/browser-fixtures";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { VaultEditor } from "@/systems/vault/components/vault-editor";
import { VaultSecretsList } from "@/systems/vault/components/vault-secrets-list";
import { VaultSecurityNote } from "@/systems/vault/components/vault-security-note";
import type { VaultDraft } from "@/systems/vault/hooks/vault-page-logic";
import { normalizeVaultRef } from "@/systems/vault/lib/normalize-vault-ref";
import { VAULT_NAMESPACES, type VaultSecret } from "@/systems/vault/types";
import { Desk } from "./desk";
import { visit, type Scene } from "./navigation";

function metadata(ref: string, kind = "password"): VaultSecret {
  return {
    ref,
    namespace: ref.slice(6).split("/")[0] ?? "browser",
    kind,
    present: true,
    created_at: "2026-12-11T17:30:00Z",
    updated_at: "2026-12-18T17:42:00Z",
  };
}

function entry(ref: string): VaultDraft {
  return { ref, kind: "", secretValue: "", overwriteConfirmed: false };
}

function VaultContent({ state, viewer }: Scene) {
  const [filters, setFilters] = useState<VaultFilters>({
    namespace: "browser",
    query: "",
    view: "rows",
  });
  const { namespace, query, view } = filters;
  const [inventory, setInventory] = useState(() => initialSecrets(state));
  const [draft, setDraft] = useState<VaultDraft | null>(() => initialDraft(state, viewer));
  const [deleting, setDeleting] = useState(!viewer && state === "delete" ? secretRef : "");
  const create = !viewer && (
    <Button size="sm" onClick={() => setDraft(entry(secretRef))}>
      <Plus />
      New secret
    </Button>
  );
  useTopbarSlot({
    actions: create,
    toolbar: (
      <ListingToolbar>
        <ListingToolbar.Leading>
          <ListingToolbar.Search
            placeholder="Search secrets"
            aria-label="Search secrets"
            value={query}
            onChange={value => setFilters({ ...filters, query: value })}
          />
          <ListingToolbar.Filters>
            <NativeSelect
              aria-label="Namespace"
              value={namespace}
              onChange={event => setFilters({ ...filters, namespace: event.target.value })}
            >
              <option value="all">All namespaces</option>
              {[...VAULT_NAMESPACES, "browser"].map(value => (
                <option key={value}>{value}</option>
              ))}
            </NativeSelect>
          </ListingToolbar.Filters>
        </ListingToolbar.Leading>
        <ListingToolbar.Trailing>
          <ListingToolbar.ViewToggle
            value={view}
            onChange={value => setFilters({ ...filters, view: value })}
          />
        </ListingToolbar.Trailing>
      </ListingToolbar>
    ),
  });
  return (
    <ListingPage>
      <VaultSecurityNote />
      {namespace === "browser" && (
        <Alert className="mb-4">
          <ShieldCheck />
          <AlertDescription>
            Browser can fill a secret only on an approved origin in this workspace.
            {!viewer && (
              <Button
                variant="secondary"
                size="sm"
                className="mt-2 w-fit"
                onClick={() => visit("settings", "policy")}
              >
                Configure origin policy
              </Button>
            )}
          </AlertDescription>
        </Alert>
      )}
      <SecretList
        state={state}
        viewer={viewer}
        inventory={inventory}
        filters={filters}
        create={create}
        clearSearch={() => setFilters({ ...filters, query: "" })}
        setDraft={setDraft}
        setDeleting={setDeleting}
      />
      {draft && (
        <SecretEditor
          draft={draft}
          inventory={inventory}
          setDraft={setDraft}
          onSave={name => {
            setInventory([
              metadata(name, draft.kind || "password"),
              ...inventory.filter(item => item.ref !== name),
            ]);
            setFilters({ namespace: "browser", query: "", view });
            setDraft(null);
          }}
        />
      )}
      <DeleteSecret
        deleting={deleting}
        close={() => setDeleting("")}
        onDelete={() => {
          setInventory(inventory.filter(item => item.ref !== deleting));
          setDeleting("");
        }}
      />
    </ListingPage>
  );
}

export function BrowserVault(props: Scene) {
  return (
    <Desk active="vault">
      <OsWindowSurface
        title="Vault"
        glyph={<KeyRound className="size-4" />}
        onClose={() => visit("settings")}
      >
        <VaultContent {...props} />
      </OsWindowSurface>
    </Desk>
  );
}

type VaultFilters = { namespace: string; query: string; view: ListingViewMode };

function initialSecrets(state: string) {
  return [
    ...(["empty", "create"].includes(state)
      ? []
      : [metadata(secretRef), metadata("vault:browser/checkout-reader")]),
    metadata("vault:providers/atlas/key", "api_key"),
  ];
}

function initialDraft(state: string, viewer: boolean) {
  return !viewer && ["create", "edit"].includes(state) ? entry(secretRef) : null;
}

function emptyTitle(query: string, namespace: string) {
  if (query) return "No matching secrets";
  return namespace === "browser" ? "No browser secrets" : "No secrets";
}

function SecretList({
  state,
  viewer,
  inventory,
  filters,
  create,
  clearSearch,
  setDraft,
  setDeleting,
}: Scene & {
  inventory: VaultSecret[];
  filters: VaultFilters;
  create: ReactNode;
  clearSearch: () => void;
  setDraft: (draft: VaultDraft) => void;
  setDeleting: (name: string) => void;
}) {
  const { query, namespace, view } = filters;
  const list = inventory.filter(
    item => (namespace === "all" || item.namespace === namespace) && item.ref.includes(query.trim())
  );

  return (
    <VaultSecretsList
      secrets={list}
      view={view}
      isLoading={state === "loading"}
      emptyTitle={emptyTitle(query, namespace)}
      emptyDescription={query ? "Try a different name." : "This namespace has no saved secrets."}
      emptyAction={
        query ? (
          <Button variant="secondary" onClick={clearSearch}>
            Clear search
          </Button>
        ) : (
          create
        )
      }
      onSelect={viewer ? undefined : item => setDraft(entry(item.ref))}
      onDelete={viewer ? undefined : item => setDeleting(item.ref)}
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
      error={name && !validName && !exists ? "Enter a browser secret name." : null}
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
  return (
    <ConfirmDialog
      open={!!deleting}
      title="Delete secret?"
      description={"Anything that uses " + deleting + " stops working."}
      cancelLabel="Cancel"
      confirmLabel="Delete secret"
      tone="destructive"
      confirmTyping={deleting}
      onOpenChange={next => !next && close()}
      onConfirm={onDelete}
    />
  );
}
