import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";
import { useDeferredValue, useState } from "react";

import {
  Button,
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  Pill,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Spinner,
} from "@compozy/ui";
import { Check, ChevronDown } from "@compozy/ui/icons";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { sessionChangeBasesOptions } from "../../lib/session-changes-query";

export interface BaseRefSelectorProps {
  workspaceId: string;
  sessionId: string;
  /** The base the summary compared against. */
  value: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSelect: (ref: string) => void;
}

/**
 * The `head → base ▾` base picker (US-008.AC-2): local and remote-tracking branches from the
 * daemon's base list, filtered on the server, with the default marked.
 */
export function BaseRefSelector({
  workspaceId,
  sessionId,
  value,
  open,
  onOpenChange,
  onSelect,
}: BaseRefSelectorProps) {
  const locale = useLocale();

  const [query, setQuery] = useState("");
  const deferredQuery = useDeferredValue(query.trim());
  const computerId = useCurrentComputerId();
  const bases = useQuery({
    ...sessionChangeBasesOptions(workspaceId, sessionId, deferredQuery, computerId),
    enabled: open,
  });
  const refs = bases.data?.refs ?? [];
  const typed = query.trim();
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="xs"
            className="min-w-0 max-w-[65%] font-mono"
            aria-label={m.session_work_base_value({ value }, { locale })}
            data-testid="changes-base-selector"
          />
        }
      >
        <span className="min-w-0 truncate">{value}</span>
        <ChevronDown aria-hidden data-icon="inline-end" />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64 max-w-[calc(100dvw-2rem)] gap-0 p-0">
        <Command shouldFilter={false} className="bg-transparent p-0 shadow-none">
          <CommandInput
            autoFocus
            value={query}
            onValueChange={setQuery}
            placeholder={m.session_work_filter_branches({}, { locale })}
            aria-label={m.session_work_filter_branches_2({}, { locale })}
          />
          <CommandList className="max-h-64">
            {bases.isPending && !typed ? (
              <div className="flex justify-center p-3">
                <Spinner aria-label={m.session_work_loading_branches({}, { locale })} />
              </div>
            ) : (
              <CommandEmpty>
                {bases.isError
                  ? m.session_work_couldnt_list_branches({}, { locale })
                  : m.session_work_no_branches_match({}, { locale })}
              </CommandEmpty>
            )}
            <CommandGroup>
              {refs.map(ref => (
                <CommandItem
                  key={ref.ref}
                  value={ref.ref}
                  data-testid="changes-base-option"
                  onSelect={() => {
                    onSelect(ref.ref);
                    onOpenChange(false);
                  }}
                >
                  <Check
                    aria-hidden
                    className={ref.ref === value ? "size-3.5" : "size-3.5 opacity-0"}
                  />
                  <span className="min-w-0 flex-1 wrap-anywhere font-mono text-xs whitespace-normal">
                    {ref.ref}
                  </span>
                  {ref.is_default ? (
                    <Pill size="xs" tone="neutral">
                      {m.session_work_default({}, { locale })}
                    </Pill>
                  ) : null}
                </CommandItem>
              ))}
              {/* Any ref git resolves (`main~1`, a tag, a SHA) is a valid base. */}
              {typed && !refs.some(ref => ref.ref === typed) ? (
                <CommandItem
                  value={`custom:${typed}`}
                  data-testid="changes-base-custom"
                  onSelect={() => {
                    onSelect(typed);
                    onOpenChange(false);
                  }}
                >
                  <span className="min-w-0 flex-1 truncate text-xs">
                    {m.session_work_compare_against({}, { locale })}{" "}
                    <span className="font-mono">{typed}</span>
                  </span>
                </CommandItem>
              ) : null}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
