import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Plus, X } from "@compozy/ui/icons";

import { Button, NativeSelect, NativeSelectOption } from "@compozy/ui";

import { useLocalRowKeys } from "@/hooks/use-local-row-keys";

import type { LoopReferenceSuggestion } from "../../lib/loop-references";
import { LoopEditorJsonField } from "./loop-editor-json-field";
import { LoopReferenceInput } from "./loop-reference-input";

/** One `dsl.EffectSpec` row: exactly one of `{emit:{kind,payload?}}` or `{tool,with}`. */
type EffectRow = {
  emit?: { kind?: string; payload?: unknown };
  tool?: string;
  with?: unknown;
};

type EffectShape = "emit" | "tool";

interface LoopEditorEffectsProps {
  value: unknown;
  /** `undefined` clears the whole list path, so no `on_*: []` ever reaches the definition. */
  onChange: (effects: EffectRow[] | undefined) => void;
  suggestions?: readonly LoopReferenceSuggestion[];
  disabled?: boolean;
  testId: string;
  /** Human label of the owning trigger, used for accessible per-row names. */
  label: string;
}

const EMPTY_REFERENCE_SUGGESTIONS: readonly LoopReferenceSuggestion[] = [];

function asRows(value: unknown): EffectRow[] {
  return Array.isArray(value)
    ? (value.filter(item => item && typeof item === "object") as EffectRow[])
    : [];
}

function str(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function shapeOf(row: EffectRow): EffectShape {
  return row.emit !== undefined ? "emit" : "tool";
}

/** Rebuilds the row so switching shape cannot retain fields from the other variant. */
function withShape(row: EffectRow, shape: EffectShape): EffectRow {
  if (shape === "emit") return { emit: { kind: str(row.tool) || str(row.emit?.kind) } };
  return { tool: str(row.tool) || str(row.emit?.kind) };
}

/** Effect-list editor. Rows are emit XOR tool; semantic validation stays daemon-owned. */
export function LoopEditorEffects({
  value,
  onChange,
  suggestions = EMPTY_REFERENCE_SUGGESTIONS,
  disabled = false,
  testId,
  label,
}: LoopEditorEffectsProps) {
  const locale = useLocale();

  const rows = asRows(value);
  // Row ids are component-local: they stabilize editor instances without entering the loop DSL.
  const rowKeys = useLocalRowKeys(rows, "effect");

  const replace = (index: number, row: EffectRow) => {
    onChange(rows.map((entry, i) => (i === index ? row : entry)));
  };
  const remove = (index: number) => {
    rowKeys.remove(index);
    const next = rows.filter((_, i) => i !== index);
    onChange(next.length === 0 ? undefined : next);
  };
  const add = () => {
    rowKeys.append();
    onChange([...rows, { emit: { kind: "" } }]);
  };

  return (
    <div className="flex flex-col gap-2" data-testid={testId}>
      {rows.map((row, index) => {
        const shape = shapeOf(row);
        const rowName = m.loops_label_effect_value({ label, value: index + 1 }, { locale });
        return (
          <div
            key={rowKeys.keys[index]}
            className="rounded-md bg-sunken p-2"
            data-testid={`${testId}-row`}
            data-shape={shape}
          >
            <div className="flex items-center gap-2">
              <span className="text-badge text-faint">{m.loops_shape({}, { locale })}</span>
              <div className="w-18 shrink-0">
                <NativeSelect
                  value={shape}
                  disabled={disabled}
                  onChange={event =>
                    replace(index, withShape(row, event.target.value as EffectShape))
                  }
                  aria-label={m.loops_rowname_shape({ rowName }, { locale })}
                  data-testid={`${testId}-shape-${index}`}
                >
                  <NativeSelectOption value="emit">
                    {m.loops_emit({}, { locale })}
                  </NativeSelectOption>
                  <NativeSelectOption value="tool">
                    {m.loops_tool_2({}, { locale })}
                  </NativeSelectOption>
                </NativeSelect>
              </div>
              <span className="text-badge text-faint">
                {shape === "emit" ? m.loops_kind_2({}, { locale }) : m.loops_tool_2({}, { locale })}
              </span>
              <div className="min-w-0 flex-1">
                <div>
                  <LoopReferenceInput
                    value={shape === "emit" ? str(row.emit?.kind) : str(row.tool)}
                    onChange={next =>
                      replace(
                        index,
                        shape === "emit"
                          ? { emit: { ...row.emit, kind: next } }
                          : { ...row, tool: next }
                      )
                    }
                    suggestions={suggestions}
                    disabled={disabled}
                    mono
                    placeholder={shape === "emit" ? "task_retrying" : "compozy__task_list"}
                    ariaLabel={`${rowName} ${shape === "emit" ? m.loops_event_kind({}, { locale }) : m.loops_tool_id({}, { locale })}`}
                    testId={`${testId}-${shape === "emit" ? "kind" : "tool"}-${index}`}
                  />
                </div>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                disabled={disabled}
                onClick={() => remove(index)}
                aria-label={m.loops_remove_rowname({ rowName }, { locale })}
              >
                <X aria-hidden="true" />
              </Button>
            </div>
            <details
              className="mt-2"
              open={(shape === "emit" ? row.emit?.payload : row.with) !== undefined || undefined}
            >
              <summary className="cursor-pointer text-form-hint text-subtle">
                {shape === "emit"
                  ? m.loops_event_data({}, { locale })
                  : m.loops_tool_arguments_2({}, { locale })}{" "}
                {m.loops_optional_2({}, { locale })}
              </summary>
              <div className="mt-1">
                <LoopEditorJsonField
                  key={shape}
                  value={shape === "emit" ? row.emit?.payload : row.with}
                  disabled={disabled}
                  placeholder={
                    shape === "emit"
                      ? m.loops_event_details({}, { locale })
                      : m.loops_tool_arguments({}, { locale })
                  }
                  ariaLabel={`${rowName} ${shape === "emit" ? m.loops_data_2({}, { locale }) : m.loops_arguments({}, { locale })}`}
                  testId={`${testId}-${shape === "emit" ? "payload" : "with"}-${index}`}
                  className="min-h-14 resize-y text-form-input leading-relaxed"
                  onCommit={parsed =>
                    replace(
                      index,
                      shape === "emit"
                        ? {
                            emit: {
                              kind: str(row.emit?.kind),
                              ...(parsed === undefined ? {} : { payload: parsed }),
                            },
                          }
                        : {
                            tool: str(row.tool),
                            ...(parsed === undefined ? {} : { with: parsed }),
                          }
                    )
                  }
                />
              </div>
            </details>
          </div>
        );
      })}
      <Button
        type="button"
        variant="quiet"
        size="sm"
        disabled={disabled}
        onClick={add}
        data-testid={`${testId}-add`}
      >
        <Plus aria-hidden="true" />
        {m.loops_add_effect({}, { locale })}
      </Button>
    </div>
  );
}
