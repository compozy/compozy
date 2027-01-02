import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Spinner,
} from "@compozy/ui";
import { ChevronDownIcon, Hourglass } from "@compozy/ui/icons";
import { useId } from "react";

import type { RuntimeSpeed } from "@/lib/api-contract";
import type { RuntimeSelectorValue } from "@/systems/runtime";

import { useLimitRouteNames } from "../hooks/use-limit-route-names";
import { useQuotaWaitClock } from "../hooks/use-quota-wait-clock";
import {
  limitReserveLabel,
  limitRouteChoice,
  type SessionLimitFallback,
} from "../lib/limit-fallback";
import type { SessionRuntimePayload } from "../types";

export interface SessionLimitFallbackChipProps {
  fallback: SessionLimitFallback;
  runtime: SessionRuntimePayload;
  /** The reader cannot send messages to this session. */
  disabled: boolean;
  isSaving: boolean;
  /** Saves the model of the session, which ends the episode in the daemon. */
  onChoose: (value: RuntimeSelectorValue, speed: RuntimeSpeed) => void;
}

/**
 * The reserve model that answers now, beside the model that the person selected. Each way out is the
 * person's own model choice, so the daemon changes no model for this conversation after it.
 */
export function SessionLimitFallbackChip({
  fallback,
  runtime,
  disabled,
  isSaving,
  onChoose,
}: SessionLimitFallbackChipProps) {
  const locale = useLocale();
  const noteId = useId();
  const now = useQuotaWaitClock(Boolean(fallback.until));
  const names = useLimitRouteNames(fallback.from, fallback.to);
  if (names === null) return null;

  const label = limitReserveLabel(names.to, fallback.until, now, locale);
  const goBack = () => {
    // During the episode the daemon keeps the selected model in `requested`.
    const { value, speed } = limitRouteChoice(fallback.from, runtime.requested);
    onChoose(value, speed);
  };
  const stay = () => {
    const { value, speed } = limitRouteChoice(fallback.to, runtime.effective);
    onChoose(value, speed);
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-busy={isSaving}
            className="min-w-0 max-w-full pointer-coarse:min-h-11"
            data-testid="session-limit-fallback"
            disabled={disabled || isSaving}
            size="xs"
            type="button"
            variant="ghost"
          />
        }
      >
        {isSaving ? (
          <Spinner aria-hidden="true" className="size-3" />
        ) : (
          <Hourglass aria-hidden="true" className="size-3 shrink-0" />
        )}
        <span className="min-w-0 truncate">{label}</span>
        <ChevronDownIcon aria-hidden="true" className="size-3 shrink-0" />
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="start"
        aria-describedby={noteId}
        aria-label={label}
        className="w-72 max-w-[calc(100vw-1rem)]"
      >
        <p className="px-2.5 pt-1.5 pb-1 text-form-hint text-subtle" id={noteId}>
          {m.transcript_limit_choice_note({ from: names.from }, { locale })}
        </p>
        <DropdownMenuGroup>
          <DropdownMenuItem data-testid="session-limit-go-back" onClick={goBack}>
            {m.transcript_limit_go_back({}, { locale })}
          </DropdownMenuItem>
          <DropdownMenuItem data-testid="session-limit-stay" onClick={stay}>
            {m.transcript_limit_stay({}, { locale })}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
