import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Button, FormSection, SecretField } from "@compozy/ui";
import { KeyRound } from "@compozy/ui/icons";

import {
  isSecretEnvUnset,
  type MCPDraft,
  type MCPDraftErrors,
  type MCPSecretEnvEntry,
} from "../lib/mcp-editor-model";
import type { MCPSecretRowKeys } from "./mcp-editor-stdio-section";

export type MCPVaultInventory =
  | { status: "loading" }
  | { status: "error"; message: string; retry: () => void }
  | { status: "ready"; refs: string[] };

export interface MCPSecretKeyFieldProps {
  entry: MCPSecretEnvEntry;
  index: number;
  error?: string;
  onBlur?: () => void;
  /** Explicit, query-backed `vault:mcp/**` inventory state. */
  vaultInventory: MCPVaultInventory;
  onChange: (entry: MCPSecretEnvEntry) => void;
}

/**
 * One write-only key on `SecretField`: a configured binding shows presence and is kept unless
 * replaced, a new value is typed once, or an existing Vault ref is bound instead. The bound
 * identifier and value are never read back.
 */
export function MCPSecretKeyField({
  entry,
  index,
  error,
  onBlur,
  vaultInventory,
  onChange,
}: MCPSecretKeyFieldProps) {
  const locale = useLocale();

  const binding = entry.binding;
  const refs = vaultInventory.status === "ready" ? vaultInventory.refs : [];
  // Presence belongs to the original key; a renamed key needs a new value.
  const present =
    binding.existing &&
    (entry.originalKey === undefined || entry.key.trim() === entry.originalKey.trim());
  const update = (patch: Partial<MCPSecretEnvEntry["binding"]>) =>
    onChange({ ...entry, binding: { ...binding, ...patch } });

  return (
    <SecretField
      binding={{
        sources: refs.map(ref => ({ ref, present: true })),
        selectedRef: binding.vaultRef,
        onSelectRef: vaultRef => update({ mode: "ref", vaultRef }),
        loading: vaultInventory.status === "loading",
        error:
          vaultInventory.status === "error" ? (
            <span className="flex items-center gap-2">
              {vaultInventory.message}
              <Button onClick={vaultInventory.retry} size="xs" type="button" variant="ghost">
                {m.settings_mcp_retry({}, { locale })}
              </Button>
            </span>
          ) : undefined,
        emptyLabel: m.settings_mcp_no_keys_saved_in_your_vault_for_mcp({}, { locale }),
        namespaceLabel: "vault:mcp",
      }}
      editing={binding.mode !== "preserve"}
      error={error}
      id={`mcp-key-${index}`}
      label={<span className="font-mono">{entry.key.trim()}</span>}
      onBlur={onBlur}
      mode={binding.mode === "ref" ? "source" : "value"}
      onEditingChange={editing =>
        update(editing ? { mode: "typed", typedValue: "" } : { mode: "preserve", typedValue: "" })
      }
      onModeChange={mode =>
        update(
          mode === "source"
            ? { mode: "ref", vaultRef: binding.vaultRef || refs[0] || "" }
            : { mode: "typed" }
        )
      }
      onValueChange={typedValue => update({ mode: "typed", typedValue })}
      placeholder={m.settings_mcp_paste_the_key({}, { locale })}
      present={present}
      presenceLabel={m.settings_mcp_saved_in_your_vault({}, { locale })}
      required
      sourceModeLabel={m.settings_mcp_use_vault({}, { locale })}
      testIdPrefix={`settings-mcp-servers-editor-secret-value-${index}`}
      value={binding.typedValue}
    />
  );
}

/**
 * "Key it needs": every named secret of a local program, shown outside More options because the
 * server can't start without them. Names are managed under More options.
 */
export function MCPEditorKeysSection({
  draft,
  errors,
  vaultInventory,
  rowKeys,
  onChange,
}: {
  draft: MCPDraft;
  errors: MCPDraftErrors;
  vaultInventory: MCPVaultInventory;
  /** The editor's identities for `draft.secretEnv`, so a removed row never shifts another's. */
  rowKeys: MCPSecretRowKeys;
  onChange: (updater: (draft: MCPDraft) => MCPDraft) => void;
}) {
  const locale = useLocale();

  const named = draft.secretEnv.flatMap((entry, index) =>
    entry.key.trim() ? [{ entry, index, rowKey: rowKeys.keys[index] ?? String(index) }] : []
  );
  // A missing value speaks up once its field was left; the count above says it from the start.
  const [left, setLeft] = useState<ReadonlySet<string>>(() => new Set());
  if (draft.transport !== "stdio" || named.length === 0) return null;
  const missing = named.filter(({ entry }) => isSecretEnvUnset(entry)).length;
  return (
    <FormSection
      data-testid="settings-mcp-editor-keys"
      description={m.settings_mcp_saved_in_your_vault_nobody_sees_it_again({}, { locale })}
      icon={KeyRound}
      rightLabel={
        missing > 0 ? m.settings_mcp_missing_required({ missing }, { locale }) : undefined
      }
      title={
        named.length === 1
          ? m.settings_mcp_key_it_needs({}, { locale })
          : m.settings_mcp_keys_it_needs({}, { locale })
      }
    >
      {named.map(({ entry, index, rowKey }) => (
        <MCPSecretKeyField
          entry={entry}
          error={left.has(rowKey) ? errors.secretEnv?.[index] : undefined}
          index={index}
          onBlur={() => setLeft(current => new Set(current).add(rowKey))}
          key={rowKey}
          onChange={next =>
            onChange(current => ({
              ...current,
              secretEnv: current.secretEnv.map((candidate, i) => (i === index ? next : candidate)),
            }))
          }
          vaultInventory={vaultInventory}
        />
      ))}
    </FormSection>
  );
}
