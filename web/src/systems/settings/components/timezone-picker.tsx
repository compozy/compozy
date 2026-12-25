import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";

import {
  Button,
  CommandEmpty,
  CommandGroup,
  CommandItem,
  CommandList,
  CommandSelect,
  CommandSelectShell,
  CommandSelectTrigger,
} from "@compozy/ui";

const INHERIT_ITEM_VALUE = "__inherit__";

interface TimezonePickerProps {
  /** IANA zone, or "" when the setting is unset. */
  value: string;
  "aria-label": string;
  "data-testid"?: string;
  hostTimezone?: string;
  /** Zone used while `value` is "", shown on the trigger and as the option that clears `value`. */
  inheritedTimezone?: string;
  /** Full label of the option that clears `value`; requires `inheritedTimezone`. */
  inheritLabel?: string;
  /** Trigger note after the inherited zone while `value` is "". */
  inheritedNote?: string;
  /** Trigger label while `value` is "" and nothing is inherited. */
  placeholder?: string;
  onChange: (zone: string) => void;
}

export function TimezonePicker({
  value,
  "aria-label": ariaLabel,
  "data-testid": testId,
  hostTimezone,
  inheritedTimezone,
  inheritLabel,
  inheritedNote,
  placeholder,
  onChange,
}: TimezonePickerProps) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [supportedZones] = useState(() => Intl.supportedValuesOf("timeZone"));
  const triggerRef = useRef<HTMLButtonElement>(null);
  const searchedZone = resolveSearchTimezone(search);
  const zones = [
    ...new Set(
      ["UTC", ...supportedZones, value, hostTimezone, searchedZone].filter((zone): zone is string =>
        Boolean(zone)
      )
    ),
  ].sort();
  const inherits = inheritedTimezone !== undefined && inheritLabel !== undefined;
  const label =
    value ||
    (inherits
      ? `${inheritedTimezone} (${inheritedNote ?? m.settings_forms_inherited({}, { locale })})`
      : (placeholder ?? m.settings_forms_not_set({}, { locale })));

  function handleOpenChange(nextOpen: boolean) {
    setOpen(nextOpen);
    setSearch("");
  }

  function select(zone: string) {
    onChange(zone);
    handleOpenChange(false);
  }

  return (
    <div className="flex w-56 max-w-full min-w-0 flex-col items-start gap-2">
      <CommandSelect open={open} onOpenChange={handleOpenChange}>
        <CommandSelectTrigger
          className="font-mono"
          data-testid={testId}
          fieldLabel={ariaLabel}
          label={label}
          ref={triggerRef}
          selected={value !== ""}
        />
        <CommandSelectShell
          inputPlaceholder={m.settings_forms_search_time_zones({}, { locale })}
          inputProps={{ value: search, onValueChange: setSearch }}
          commandProps={{ label: m.settings_forms_search_time_zones_9({}, { locale }) }}
        >
          <CommandList>
            <CommandEmpty>{m.settings_forms_no_time_zones_found({}, { locale })}</CommandEmpty>
            {inherits && value !== "" ? (
              <CommandGroup>
                <CommandItem
                  value={INHERIT_ITEM_VALUE}
                  keywords={[inheritLabel, inheritedTimezone]}
                  onSelect={() => select("")}
                >
                  {inheritLabel}
                </CommandItem>
              </CommandGroup>
            ) : null}
            {zones.map(zone => (
              <CommandItem
                key={zone}
                value={zone}
                keywords={zone === searchedZone ? [search] : undefined}
                onSelect={() => select(zone)}
              >
                {zone}
              </CommandItem>
            ))}
          </CommandList>
        </CommandSelectShell>
      </CommandSelect>
      {hostTimezone && value !== hostTimezone ? (
        <Button
          variant="link"
          size="sm"
          className="h-auto whitespace-normal p-0 text-start wrap-anywhere"
          onClick={() => {
            // The link goes away with this choice, so the focus moves to the field it set.
            triggerRef.current?.focus();
            onChange(hostTimezone);
          }}
        >
          {m.settings_forms_use_this_machines_time_zone({}, { locale })}
          {hostTimezone})
        </Button>
      ) : null}
    </div>
  );
}

function resolveSearchTimezone(search: string): string | undefined {
  if (!search.trim()) return undefined;
  try {
    const zone = new Intl.DateTimeFormat(getLocale(), { timeZone: search.trim() }).resolvedOptions()
      .timeZone;
    // Intl also accepts numeric offsets, which are not IANA names accepted by the daemon.
    return /^[+-]/.test(zone) ? undefined : zone;
  } catch {
    return undefined;
  }
}
