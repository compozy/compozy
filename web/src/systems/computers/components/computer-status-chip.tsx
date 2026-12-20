import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/computers";
import type { ComponentProps } from "react";

import { cn, Pill, Spinner, type PillTone } from "@compozy/ui";

import type { ComputerStatus } from "../mocks/remote-computers-fixtures";

interface StatusPresentation {
  label: string;
  tone: PillTone;
  spinning?: boolean;
}

const COMPUTER_STATUS_PRESENTATION = (
  locale: Locale
): Record<ComputerStatus, StatusPresentation> => ({
  connected: {
    get label() {
      return m.computers_connected({}, { locale });
    },
    tone: "success",
  },
  connecting: {
    get label() {
      return m.computers_connecting_9({}, { locale });
    },
    tone: "neutral",
    spinning: true,
  },
  offline: {
    get label() {
      return m.computers_offline({}, { locale });
    },
    tone: "neutral",
  },
  needs_attention: {
    get label() {
      return m.computers_needs_attention({}, { locale });
    },
    tone: "warning",
  },
  incompatible: {
    get label() {
      return m.computers_incompatible({}, { locale });
    },
    tone: "warning",
  },
  needs_pro: {
    get label() {
      return m.computers_needs_pro({}, { locale });
    },
    tone: "brand",
  },
  disabled: {
    get label() {
      return m.computers_turned_off({}, { locale });
    },
    tone: "neutral",
  },
});

export interface ComputerStatusChipProps extends Omit<ComponentProps<"span">, "children"> {
  status: ComputerStatus;
  /** Screen-reader detail when the chip summarizes a failure or pending step. */
  detail?: string;
  /** Optional click handler (e.g. opening Computer details from a row). */
  onInspect?: () => void;
}

/**
 * Daemon-authoritative computer reachability status (`_uiux.md` §Signals):
 * plain toned dot or spinner beside text, never a boxed plate.
 */
export function ComputerStatusChip({
  status,
  detail,
  onInspect,
  className,
  ...props
}: ComputerStatusChipProps) {
  const locale = useLocale();

  const presentation = COMPUTER_STATUS_PRESENTATION(locale)[status];
  const content = (
    <>
      {presentation.spinning ? (
        <Spinner aria-hidden="true" className="size-3 shrink-0" />
      ) : (
        <Pill.Dot />
      )}
      {presentation.label}
      {detail ? <span className="sr-only"> — {detail}</span> : null}
    </>
  );

  if (onInspect) {
    return (
      <Pill
        data-computer-status={status}
        form="plain"
        render={
          <button
            className={cn(
              "cursor-pointer rounded-sm transition-colors duration-base hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none",
              className
            )}
            onClick={onInspect}
            type="button"
          />
        }
        tone={presentation.tone}
        {...props}
      >
        {content}
      </Pill>
    );
  }

  return (
    <Pill
      className={className}
      data-computer-status={status}
      form="plain"
      tone={presentation.tone}
      {...props}
    >
      {content}
    </Pill>
  );
}
