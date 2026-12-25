import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Input, isImeKey, Pill } from "@compozy/ui";

export interface SettingsTaglistFieldProps {
  /** Current entries, rendered as removable chips. */
  value: readonly string[];
  onChange: (next: string[]) => void;
  /** Accessible label for the add input, e.g. "Allowed MCP installs". */
  label: string;
  placeholder?: string;
  emptyLabel?: string;
  disabled?: boolean;
  "data-testid"?: string;
}

/**
 * Chip-list editor for allow-lists (prototype `.taglist`): entries render as
 * removable chips; Enter (or Add) commits the trimmed input.
 */
export function SettingsTaglistField({
  value,
  onChange,
  label,
  placeholder: providedPlaceholder,
  emptyLabel: providedEmptyLabel,
  disabled = false,
  "data-testid": testId,
}: SettingsTaglistFieldProps) {
  const locale = useLocale();
  const placeholder =
    providedPlaceholder === undefined
      ? m.settings_forms_add_entry({}, { locale })
      : providedPlaceholder;
  const emptyLabel =
    providedEmptyLabel === undefined
      ? m.settings_forms_nothing_allowed_yet({}, { locale })
      : providedEmptyLabel;

  const [draft, setDraft] = useState("");

  const commitDraft = () => {
    const entry = draft.trim();
    if (!entry) return;
    setDraft("");
    if (value.includes(entry)) return;
    onChange([...value, entry]);
  };

  const removeEntry = (entry: string) => {
    onChange(value.filter(candidate => candidate !== entry));
  };

  return (
    <div className="flex w-full flex-col gap-2" data-testid={testId ?? "settings-taglist"}>
      <div className="flex flex-wrap items-center gap-1.5">
        {value.length === 0 ? (
          <span className="text-form-hint text-subtle" data-slot="settings-taglist-empty">
            {emptyLabel}
          </span>
        ) : (
          value.map(entry => (
            <Pill className="h-auto max-w-full whitespace-normal" key={entry} mono tone="neutral">
              <bdi className="min-w-0 wrap-anywhere">{entry}</bdi>
              <Button
                aria-label={m.settings_forms_remove_entry({ entry }, { locale })}
                disabled={disabled}
                onClick={() => removeEntry(entry)}
                size="icon-xs"
                type="button"
                variant="ghost"
              >
                <X aria-hidden="true" />
              </Button>
            </Pill>
          ))
        )}
      </div>
      <div className="flex items-center gap-1.5">
        <Input
          aria-label={label}
          className="h-control-compact min-w-0 max-w-64 flex-1 font-mono text-form-input"
          disabled={disabled}
          onChange={event => setDraft(event.target.value)}
          onKeyDown={event => {
            if (event.key !== "Enter" || isImeKey(event)) return;
            event.preventDefault();
            commitDraft();
          }}
          placeholder={placeholder}
          value={draft}
        />
        <Button
          disabled={disabled || draft.trim() === ""}
          onClick={commitDraft}
          size="sm"
          type="button"
          variant="neutral"
        >
          {m.settings_forms_add({}, { locale })}
        </Button>
      </div>
    </div>
  );
}
