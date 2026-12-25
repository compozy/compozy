import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { Plus, Trash2 } from "@compozy/ui/icons";

import { Button, Empty, Input } from "@compozy/ui";

import { useLocalRowKeys } from "@/hooks/use-local-row-keys";

import type { MCPOverridePair } from "../lib/mcp-override-model";

import { MCPFieldLabel } from "./mcp-editor-fields";

/** Name/value rows an extension server override adds: env for a program, headers for a URL. */
export function MCPOverridePairsEditor({
  field,
  label,
  keyPlaceholder,
  addLabel,
  pairs,
  errors,
  disabled,
  onChange,
}: {
  field: "env" | "headers";
  label: string;
  keyPlaceholder: string;
  addLabel: string;
  pairs: MCPOverridePair[];
  errors?: Record<number, string>;
  disabled: boolean;
  onChange: (next: MCPOverridePair[]) => void;
}) {
  const locale = useLocale();

  const rowKeys = useLocalRowKeys(pairs, `mcp-override-${field}`);
  const testPrefix = `settings-mcp-override-editor-${field}`;
  const noun =
    field === "env"
      ? m.settings_mcp_setting_noun({}, { locale })
      : m.settings_mcp_header_noun({}, { locale });
  return (
    <div>
      <MCPFieldLabel hint={m.settings_mcp_name_value({}, { locale })}>{label}</MCPFieldLabel>
      <div className="flex flex-col gap-1.5" data-testid={`${testPrefix}-list`}>
        {pairs.length === 0 ? (
          <Empty
            data-testid={`${testPrefix}-empty`}
            description={m.settings_mcp_the_extensions_own_values_apply({}, { locale })}
            size="compact"
            title={m.settings_mcp_nothing_changed_yet({}, { locale })}
          />
        ) : null}
        {pairs.map((pair, index) => {
          const rowError = errors?.[index];
          const errorId = rowError ? `${rowKeys.keys[index]}-error` : undefined;
          return (
            <div key={rowKeys.keys[index]} className="@container/pair">
              <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 @sm/pair:grid-cols-[10rem_minmax(0,1fr)_auto]">
                <Input
                  aria-describedby={errorId}
                  aria-invalid={rowError ? true : undefined}
                  aria-label={m.settings_mcp_label_noun_name_value(
                    { label, noun, value: String(index + 1) },
                    { locale }
                  )}
                  className="col-span-2 w-full font-mono @sm/pair:col-span-1"
                  data-testid={`${testPrefix}-key-${index}`}
                  disabled={disabled}
                  onChange={event => {
                    const next = [...pairs];
                    next[index] = { ...pair, key: event.target.value };
                    onChange(next);
                  }}
                  placeholder={keyPlaceholder}
                  value={pair.key}
                />
                <Input
                  aria-describedby={errorId}
                  aria-invalid={rowError ? true : undefined}
                  aria-label={m.settings_mcp_label_noun_value_value(
                    { label, noun, value: String(index + 1) },
                    { locale }
                  )}
                  className="flex-1 font-mono"
                  data-testid={`${testPrefix}-value-${index}`}
                  disabled={disabled}
                  onChange={event => {
                    const next = [...pairs];
                    next[index] = { ...pair, value: event.target.value };
                    onChange(next);
                  }}
                  placeholder={m.settings_mcp_pair_value({}, { locale })}
                  value={pair.value}
                />
                <Button
                  aria-label={m.settings_mcp_remove_noun_value(
                    { noun, value: String(index + 1) },
                    { locale }
                  )}
                  data-testid={`${testPrefix}-remove-${index}`}
                  disabled={disabled}
                  onClick={() => {
                    rowKeys.remove(index);
                    onChange(pairs.filter((_, i) => i !== index));
                  }}
                  size="icon-sm"
                  type="button"
                  variant="ghost"
                >
                  <Trash2 aria-hidden="true" />
                </Button>
              </div>
              {rowError ? (
                <p
                  className="mt-1 text-form-hint wrap-anywhere text-destructive"
                  id={errorId}
                  role="alert"
                >
                  {rowError}
                </p>
              ) : null}
            </div>
          );
        })}
        <Button
          className="self-start"
          data-testid={`${testPrefix}-add`}
          disabled={disabled}
          onClick={() => {
            rowKeys.append();
            onChange([...pairs, { key: "", value: "" }]);
          }}
          size="sm"
          type="button"
          variant="ghost"
        >
          <Plus aria-hidden="true" />
          {addLabel}
        </Button>
      </div>
    </div>
  );
}
