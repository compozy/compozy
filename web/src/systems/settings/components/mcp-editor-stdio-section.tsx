import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { Button, Input } from "@compozy/ui";
import { Plus, Trash2 } from "@compozy/ui/icons";

import { useLocalRowKeys } from "@/hooks/use-local-row-keys";

/** Row identities for the draft's secret keys, shared by every view of those rows. */
export type MCPSecretRowKeys = ReturnType<typeof useLocalRowKeys>;

import type {
  MCPDraft,
  MCPDraftErrors,
  MCPEnvPair,
  MCPSecretBinding,
  MCPSecretEnvEntry,
} from "../lib/mcp-editor-model";

import { MCPFieldLabel } from "./mcp-editor-fields";
import { MCPLaunchFields } from "./mcp-editor-launch-section";

export interface MCPEditorProcessSectionProps {
  draft: MCPDraft;
  errors: MCPDraftErrors;
  /** Owned by the editor: "Key it needs" shows the same rows. */
  secretRowKeys: MCPSecretRowKeys;
  onChange: (updater: (draft: MCPDraft) => MCPDraft) => void;
}

/**
 * More options for a local program: ordered arguments, settings it reads, the names of the keys it
 * needs (their values live in "Key it needs"), its start folder and its home folder.
 *
 * Only stdio carries these — `toRequest` omits command, args, env, and secret_env entirely on a
 * remote definition — so the caller renders this only while the local transport is selected.
 */
export function MCPEditorProcessSection({
  draft,
  errors,
  secretRowKeys,
  onChange,
}: MCPEditorProcessSectionProps) {
  return (
    <div className="flex flex-col gap-5" data-testid="settings-mcp-editor-stdio">
      <ArgsEditor
        args={draft.args}
        onChange={args => onChange(current => ({ ...current, args }))}
      />
      <EnvEditor
        env={draft.env}
        errors={errors.env}
        onChange={env => onChange(current => ({ ...current, env }))}
      />
      <SecretKeyNames
        rowKeys={secretRowKeys}
        secretEnv={draft.secretEnv}
        errors={errors.secretEnv}
        onChange={secretEnv => onChange(current => ({ ...current, secretEnv }))}
      />
      <MCPLaunchFields draft={draft} onChange={onChange} />
    </div>
  );
}

function ArgsEditor({ args, onChange }: { args: string[]; onChange: (next: string[]) => void }) {
  const locale = useLocale();

  const rowKeys = useLocalRowKeys(args, "mcp-arg");
  return (
    <div>
      <MCPFieldLabel hint={m.settings_mcp_in_order({}, { locale })}>
        {m.settings_mcp_arguments({}, { locale })}
      </MCPFieldLabel>
      <div className="flex flex-col gap-1.5" data-testid="settings-mcp-servers-editor-args-list">
        {args.map((arg, index) => (
          <div key={rowKeys.keys[index]} className="flex items-center gap-2">
            <span className="w-5 text-center font-mono text-form-hint text-subtle">
              {index + 1}
            </span>
            <Input
              className="flex-1 font-mono"
              aria-label={m.settings_mcp_argument_value({ value: String(index + 1) }, { locale })}
              value={arg}
              placeholder={`arg[${index}]`}
              data-testid={`settings-mcp-servers-editor-args-input-${index}`}
              onChange={event => {
                const next = [...args];
                next[index] = event.target.value;
                onChange(next);
              }}
            />
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={m.settings_mcp_remove_argument_value(
                { value: String(index + 1) },
                { locale }
              )}
              data-testid={`settings-mcp-servers-editor-args-remove-${index}`}
              onClick={() => {
                rowKeys.remove(index);
                onChange(args.filter((_, i) => i !== index));
              }}
            >
              <Trash2 />
            </Button>
          </div>
        ))}
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="self-start"
          data-testid="settings-mcp-servers-editor-args-add"
          onClick={() => {
            rowKeys.append();
            onChange([...args, ""]);
          }}
        >
          <Plus />
          {m.settings_mcp_add_argument({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

function EnvEditor({
  env,
  errors,
  onChange,
}: {
  env: MCPEnvPair[];
  errors?: Record<number, string>;
  onChange: (next: MCPEnvPair[]) => void;
}) {
  const locale = useLocale();

  const rowKeys = useLocalRowKeys(env, "mcp-env");
  return (
    <div>
      <MCPFieldLabel hint={m.settings_mcp_not_secret({}, { locale })}>
        {m.settings_mcp_other_settings_it_reads({}, { locale })}
      </MCPFieldLabel>
      <div className="flex flex-col gap-1.5" data-testid="settings-mcp-servers-editor-env-list">
        {env.map((pair, index) => (
          <div key={rowKeys.keys[index]} className="@container/pair">
            <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 @sm/pair:grid-cols-[10rem_minmax(0,1fr)_auto]">
              <Input
                className="col-span-2 w-full font-mono @sm/pair:col-span-1"
                aria-label={m.settings_mcp_environment_key({}, { locale })}
                aria-describedby={errors?.[index] ? `${rowKeys.keys[index]}-error` : undefined}
                aria-invalid={Boolean(errors?.[index])}
                value={pair.key}
                placeholder={m.settings_mcp_env_key_placeholder({}, { locale })}
                data-testid={`settings-mcp-servers-editor-env-key-${index}`}
                onChange={event => {
                  const next = [...env];
                  next[index] = { ...pair, key: event.target.value };
                  onChange(next);
                }}
              />
              <Input
                className="flex-1 font-mono"
                aria-label={m.settings_mcp_environment_value({}, { locale })}
                aria-describedby={errors?.[index] ? `${rowKeys.keys[index]}-error` : undefined}
                aria-invalid={Boolean(errors?.[index])}
                value={pair.value}
                placeholder={
                  pair.existing && !pair.valueChanged
                    ? m.settings_mcp_configured_value({}, { locale })
                    : m.settings_mcp_pair_value({}, { locale })
                }
                data-testid={`settings-mcp-servers-editor-env-value-${index}`}
                onChange={event => {
                  const next = [...env];
                  next[index] = { ...pair, value: event.target.value, valueChanged: true };
                  onChange(next);
                }}
              />
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={m.settings_mcp_remove_environment_variable({}, { locale })}
                data-testid={`settings-mcp-servers-editor-env-remove-${index}`}
                onClick={() => {
                  rowKeys.remove(index);
                  onChange(env.filter((_, i) => i !== index));
                }}
              >
                <Trash2 />
              </Button>
            </div>
            {errors?.[index] ? (
              <p
                className="mt-1 text-form-hint wrap-anywhere text-destructive"
                id={`${rowKeys.keys[index]}-error`}
                role="alert"
              >
                {errors[index]}
              </p>
            ) : null}
          </div>
        ))}
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="self-start"
          data-testid="settings-mcp-servers-editor-env-add"
          onClick={() => {
            rowKeys.append();
            onChange([...env, { key: "", value: "" }]);
          }}
        >
          <Plus />
          {m.settings_mcp_add_setting({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

function SecretKeyNames({
  rowKeys,
  secretEnv,
  errors,
  onChange,
}: {
  rowKeys: MCPSecretRowKeys;
  secretEnv: MCPSecretEnvEntry[];
  errors?: Record<number, string>;
  onChange: (next: MCPSecretEnvEntry[]) => void;
}) {
  const locale = useLocale();

  return (
    <div>
      <MCPFieldLabel hint={m.settings_mcp_values_stay_hidden({}, { locale })}>
        {m.settings_mcp_keys_it_needs({}, { locale })}
      </MCPFieldLabel>
      <div className="flex flex-col gap-1.5" data-testid="settings-mcp-servers-editor-secret-list">
        {secretEnv.map((entry, index) => (
          <div key={rowKeys.keys[index]} className="flex items-center gap-2">
            <Input
              className="flex-1 font-mono"
              aria-label={m.settings_mcp_key_name({}, { locale })}
              aria-invalid={errors?.[index] ? true : undefined}
              value={entry.key}
              placeholder="GITHUB_TOKEN"
              data-testid={`settings-mcp-servers-editor-secret-key-${index}`}
              onChange={event =>
                onChange(
                  secretEnv.map((candidate, i) =>
                    i === index ? { ...candidate, key: event.target.value } : candidate
                  )
                )
              }
            />
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={m.settings_mcp_remove_key({}, { locale })}
              data-testid={`settings-mcp-servers-editor-secret-remove-${index}`}
              onClick={() => {
                rowKeys.remove(index);
                onChange(secretEnv.filter((_, i) => i !== index));
              }}
            >
              <Trash2 />
            </Button>
          </div>
        ))}
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="self-start"
          data-testid="settings-mcp-servers-editor-secret-add"
          onClick={() => {
            rowKeys.append();
            onChange([...secretEnv, { key: "", binding: emptyBinding() }]);
          }}
        >
          <Plus />
          {m.settings_mcp_add_key({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

function emptyBinding(): MCPSecretBinding {
  return { mode: "typed", existing: false, typedValue: "", vaultRef: "" };
}
