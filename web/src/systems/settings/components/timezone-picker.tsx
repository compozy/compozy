import { useState } from "react";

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
  /** Option label that clears `value`; requires `inheritedTimezone`. */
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
  inheritedNote = "inherited",
  placeholder = "Not set",
  onChange,
}: TimezonePickerProps) {
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [supportedZones] = useState(() => Intl.supportedValuesOf("timeZone"));
  const searchedZone = resolveSearchTimezone(search);
  const zones = [
    ...new Set(
      ["UTC", ...supportedZones, value, hostTimezone, searchedZone].filter((zone): zone is string =>
        Boolean(zone)
      )
    ),
  ].sort();
  const inherits = inheritedTimezone !== undefined && inheritLabel !== undefined;
  const label = value || (inherits ? `${inheritedTimezone} (${inheritedNote})` : placeholder);

  function handleOpenChange(nextOpen: boolean) {
    setOpen(nextOpen);
    setSearch("");
  }

  function select(zone: string) {
    onChange(zone);
    handleOpenChange(false);
  }

  return (
    <div className="flex min-w-0 flex-col items-start gap-2">
      <CommandSelect open={open} onOpenChange={handleOpenChange}>
        <CommandSelectTrigger
          aria-label={ariaLabel}
          className="w-56 max-w-full font-mono"
          data-testid={testId}
          label={label}
          selected={value !== ""}
        />
        <CommandSelectShell
          inputPlaceholder="Search time zones…"
          inputProps={{ value: search, onValueChange: setSearch }}
          commandProps={{ label: "Search time zones" }}
        >
          <CommandList>
            <CommandEmpty>No time zones found.</CommandEmpty>
            {inherits && value !== "" ? (
              <CommandGroup>
                <CommandItem
                  value={INHERIT_ITEM_VALUE}
                  keywords={[inheritLabel, inheritedTimezone]}
                  onSelect={() => select("")}
                >
                  {inheritLabel} ({inheritedTimezone})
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
      {hostTimezone ? (
        <Button
          variant="link"
          size="sm"
          className="h-auto whitespace-normal p-0 text-left"
          disabled={value === hostTimezone}
          onClick={() => onChange(hostTimezone)}
        >
          Use this machine’s time zone ({hostTimezone})
        </Button>
      ) : null}
    </div>
  );
}

function resolveSearchTimezone(search: string): string | undefined {
  if (!search.trim()) return undefined;
  try {
    const zone = new Intl.DateTimeFormat("en", { timeZone: search.trim() }).resolvedOptions()
      .timeZone;
    // Intl also accepts numeric offsets, which are not IANA names accepted by the daemon.
    return /^[+-]/.test(zone) ? undefined : zone;
  } catch {
    return undefined;
  }
}
