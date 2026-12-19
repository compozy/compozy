"use client";
import { useLocale } from "@compozy/i18n/react";

import { localeFormatter } from "../../lib/locale-formatter";
import { cn } from "../../lib/utils";
import { splitTickerText, useNumberTicker } from "./hooks/use-number-ticker";

const DIGIT_SLOTS = [
  { id: "slot-0", label: 0 },
  { id: "slot-1", label: 1 },
  { id: "slot-2", label: 2 },
  { id: "slot-3", label: 3 },
  { id: "slot-4", label: 4 },
  { id: "slot-5", label: 5 },
  { id: "slot-6", label: 6 },
  { id: "slot-7", label: 7 },
  { id: "slot-8", label: 8 },
  { id: "slot-9", label: 9 },
  { id: "slot-wrap", label: 0 },
] as const;

const numberFormat = localeFormatter(locale => new Intl.NumberFormat(locale));

export interface NumberTickerProps {
  value: number;
  /** Optional custom formatter (defaults to the selected locale). */
  format?: (value: number) => string;
  duration?: number;
  className?: string;
}

/**
 * Odometer-style rolling number ported from AffectUI `affectui-motion/number-ticker.tsx`.
 * Uses right-aligned digit keys so separators and currency symbols remain still while digits roll.
 */
export function NumberTicker({ value, format, duration = 450, className }: NumberTickerProps) {
  const locale = useLocale();
  const text = Number.isFinite(value)
    ? format
      ? format(value)
      : numberFormat(locale).format(value)
    : "-";
  const parts = splitTickerText(text);
  const { registerStack } = useNumberTicker(value, parts, duration);

  return (
    <span
      className={cn(
        "relative inline-flex leading-[1.15em] whitespace-nowrap tabular-nums",
        className
      )}
      data-slot="number-ticker"
    >
      <span className="sr-only">{text}</span>
      <span aria-hidden="true" className="inline-flex h-[1.15em] items-start leading-[1.15em]">
        {parts.map(part =>
          part.kind === "digit" ? (
            <span
              className="inline-block h-[1.15em] overflow-hidden [mask-image:linear-gradient(transparent,black_14%,black_86%,transparent)]"
              key={part.key}
            >
              <span className="flex flex-col" ref={registerStack(part.key, part.digit)}>
                {DIGIT_SLOTS.map(slot => (
                  <span className="block h-[1.15em] text-center" key={slot.id}>
                    {slot.label}
                  </span>
                ))}
              </span>
            </span>
          ) : (
            <span className="block h-[1.15em] whitespace-pre" key={part.key}>
              {part.char}
            </span>
          )
        )}
      </span>
    </span>
  );
}
