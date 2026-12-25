import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { NativeSelect, NativeSelectOption } from "@compozy/ui";

import type { RawLoopNode } from "../../lib/codec";
import type { NodeFieldEdit } from "../../lib/loop-editor-draft";
import { waitModeEdits } from "../../lib/loop-node-wait-fields";
import {
  loopEditorChoiceLabel,
  WAIT_MODES,
  type LoopWaitMode,
  type WaitModeFieldSpec,
} from "../../lib/loop-node-schema-types";

interface LoopEditorWaitModeProps {
  field: WaitModeFieldSpec;
  raw: RawLoopNode;
  disabled: boolean;
  onChangeFields: (edits: NodeFieldEdit[]) => void;
}

/**
 * The `wait` discriminator switch. It is deliberately NOT a plain select field: the linter
 * rejects any extra `params` key and requires exactly one of for/until/event, so selecting a
 * mode emits all three edits at once (`waitModeEdits`) and the draft applies them in a single
 * transition (`setNodeFields`). No intermediate two-discriminator shape is ever observable.
 */
export function LoopEditorWaitMode({
  field,
  raw,
  disabled,
  onChangeFields,
}: LoopEditorWaitModeProps) {
  const locale = useLocale();

  return (
    <div>
      <span className="mb-1.5 flex items-center gap-1.5 text-form-label font-medium text-fg-strong">
        {field.label}
        <span className="text-brand-strong" title={m.loops_required({}, { locale })}>
          *
        </span>
      </span>
      <NativeSelect
        value={field.mode ?? ""}
        disabled={disabled}
        aria-label={field.label}
        data-testid={`loop-field-${field.key}`}
        onChange={event => onChangeFields(waitModeEdits(raw, event.target.value as LoopWaitMode))}
      >
        {field.mode === null ? (
          <NativeSelectOption value="" disabled>
            {m.loops_none_declared({}, { locale })}
          </NativeSelectOption>
        ) : null}
        {WAIT_MODES.map(mode => (
          <NativeSelectOption key={mode} value={mode}>
            {loopEditorChoiceLabel(mode, locale)}
          </NativeSelectOption>
        ))}
      </NativeSelect>
      {field.hint ? (
        <p className="mt-1.5 text-form-hint leading-relaxed text-subtle">{field.hint}</p>
      ) : null}
    </div>
  );
}
