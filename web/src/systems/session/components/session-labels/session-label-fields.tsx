import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  ColorPicker,
  Input,
  NativeSelect,
  Pill,
  Popover,
  PopoverContent,
  PopoverTrigger,
  cn,
} from "@compozy/ui";
import { Plus } from "@compozy/ui/icons";

import {
  SESSION_LABEL_DEFAULT_COLOR,
  SESSION_LABEL_SWATCHES,
  type SessionLabelGroupPayload,
} from "../../lib/session-labels-types";

export interface SessionLabelDraft {
  id?: string;
  name: string;
  color: string;
  groupId: string | null;
}

export interface SessionLabelFieldsProps {
  draft: SessionLabelDraft;
  groups: readonly SessionLabelGroupPayload[];
  onChange: (draft: SessionLabelDraft) => void;
  disabled?: boolean;
}

/** Shared form fields for creating or editing a label in both the picker and Settings → Labels. */
export function SessionLabelFields({
  draft,
  groups,
  onChange,
  disabled = false,
}: SessionLabelFieldsProps) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-col gap-4 text-small-body">
      <label className="grid min-w-0 gap-1.5">
        {m.session_labels_name({}, { locale })}
        <Input
          autoFocus
          disabled={disabled}
          placeholder={m.session_labels_label_name({}, { locale })}
          value={draft.name}
          onChange={event => onChange({ ...draft, name: event.target.value })}
        />
      </label>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span>{m.session_labels_color({}, { locale })}</span>
        <div className="flex items-center gap-1">
          {SESSION_LABEL_SWATCHES.map(hex => (
            <Button
              key={hex}
              type="button"
              variant="quiet"
              size="icon-xs"
              disabled={disabled}
              aria-label={m.session_labels_use_hex({ hex }, { locale })}
              aria-pressed={hex.toLowerCase() === draft.color.toLowerCase()}
              onClick={() => onChange({ ...draft, color: hex })}
            >
              <Pill.Dot
                color={hex}
                className={cn(
                  "size-3.5",
                  hex.toLowerCase() === draft.color.toLowerCase() &&
                    "ring-1 ring-fg ring-offset-2 ring-offset-popover"
                )}
              />
            </Button>
          ))}
          <Popover>
            <PopoverTrigger
              type="button"
              disabled={disabled}
              render={
                <Button
                  variant="outline"
                  size="icon-xs"
                  aria-label={m.session_labels_custom_color({}, { locale })}
                />
              }
            >
              <Plus />
            </PopoverTrigger>
            <PopoverContent className="w-60 space-y-3">
              <ColorPicker
                value={
                  /^#[0-9a-f]{6}$/i.test(draft.color) ? draft.color : SESSION_LABEL_DEFAULT_COLOR
                }
                onChange={color => onChange({ ...draft, color })}
              />
              <Input
                aria-label={m.session_labels_hex_color({}, { locale })}
                disabled={disabled}
                value={draft.color}
                onChange={event => onChange({ ...draft, color: event.target.value })}
              />
            </PopoverContent>
          </Popover>
        </div>
      </div>
      <label className="flex items-center justify-between gap-2">
        {m.session_labels_group({}, { locale })}
        <NativeSelect
          aria-label={m.session_labels_group({}, { locale })}
          disabled={disabled}
          className="min-w-0 max-w-52 [&_select]:max-w-full"
          value={draft.groupId ?? ""}
          onChange={event =>
            onChange({
              ...draft,
              groupId: event.target.value === "" ? null : event.target.value,
            })
          }
        >
          {groups.map(group => (
            <option key={group.id} value={group.id}>
              {group.name}
            </option>
          ))}
          <option value="">{m.session_labels_ungrouped({}, { locale })}</option>
        </NativeSelect>
      </label>
      <div className="flex min-w-0 items-center justify-between gap-3 border-t border-line-soft pt-3 text-subtle">
        {m.session_labels_preview({}, { locale })}
        <Pill form="hollow" size="md" className="min-w-0 shrink text-fg">
          <Pill.Dot color={draft.color} />
          <span className="truncate">
            {draft.name.trim() || m.session_labels_label_name({}, { locale })}
          </span>
        </Pill>
      </div>
    </div>
  );
}
