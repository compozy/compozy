import { useState } from "react";
import type { ListingViewMode } from "@compozy/ui";
import { secretRef } from "@/systems/browser/mocks/browser-fixtures";
import type { VaultDraft } from "@/systems/vault/hooks/vault-page-logic";
import type { VaultSecret } from "@/systems/vault/types";
import type { Scene } from "../navigation";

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

export type VaultFilters = { namespace: string; query: string; view: ListingViewMode };

function initialSecrets(state: string) {
  return [
    ...(["empty", "create"].includes(state)
      ? []
      : [metadata(secretRef), metadata("vault:browser/checkout-reader")]),
    metadata("vault:providers/atlas/key", "api_key"),
  ];
}

export function useVaultPreview({ state, viewer }: Scene) {
  const [filters, setFilters] = useState<VaultFilters>({
    namespace: "browser",
    query: "",
    view: "rows",
  });
  const [loading, setLoading] = useState(state === "loading");
  const [inventory, setInventory] = useState(() => initialSecrets(state));
  const initial = viewer ? "list" : state;
  const [draft, setDraft] = useState<VaultDraft | null>(() =>
    initial === "create" ? entry(secretRef) : null
  );
  const [selected, setSelected] = useState(initial === "edit" ? secretRef : "");
  const [deleting, setDeleting] = useState(initial === "delete" ? secretRef : "");
  const { query, namespace } = filters;
  const secrets = inventory.filter(
    item => (namespace === "all" || item.namespace === namespace) && item.ref.includes(query.trim())
  );

  function save(name: string) {
    if (!draft) return;
    setInventory([
      metadata(name, draft.kind || "password"),
      ...inventory.filter(item => item.ref !== name),
    ]);
    setFilters({ ...filters, namespace: "browser", query: "" });
    setLoading(false);
    setDraft(null);
  }

  function replace() {
    const updated = new Date().toISOString();
    setInventory(
      inventory.map(item => (item.ref === selected ? { ...item, updated_at: updated } : item))
    );
    setSelected("");
  }

  function remove() {
    setInventory(inventory.filter(item => item.ref !== deleting));
    setSelected("");
    setDeleting("");
  }

  return {
    filters,
    setFilters,
    loading,
    secrets,
    inventory,
    draft,
    setDraft,
    deleting,
    secret: inventory.find(item => item.ref === selected),
    clear: () => setFilters({ ...filters, query: "" }),
    refresh: () => setLoading(false),
    create: viewer ? undefined : () => setDraft(entry("vault:browser/")),
    inspect: (item: VaultSecret) => setSelected(item.ref),
    requestDelete: (item: VaultSecret) => setDeleting(item.ref),
    closeSheet: () => setSelected(""),
    closeDelete: () => setDeleting(""),
    save,
    replace,
    remove,
  };
}
