/**
 * Odometer-style rolling number for header counts, badges, and usage totals.
 * Ported from AffectUI `affectui-motion/number-ticker.tsx` using CompozyOS tokens.
 */
import "./swarm.css";

import { cn } from "@compozy/ui";

import { splitFormattedNumber, useNumberTicker } from "./hooks/use-number-ticker";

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

export interface NumberTickerProps {
  value: number;
  format?: Intl.NumberFormatOptions;
  duration?: number;
  className?: string;
}

export function NumberTicker({ value, format, duration = 450, className }: NumberTickerProps) {
  const text = Number.isFinite(value) ? new Intl.NumberFormat("en-US", format).format(value) : "–";
  const parts = splitFormattedNumber(text);
  const { registerStack } = useNumberTicker(value, parts, duration);

  return (
    <span
      className={cn(
        "relative inline-flex leading-[1.15em] whitespace-nowrap tabular-nums",
        className
      )}
    >
      <span className="sr-only">{text}</span>
      <span aria-hidden="true" className="inline-flex h-[1.15em] items-start leading-[1.15em]">
        {parts.map(part =>
          part.kind === "digit" ? (
            <span
              className="swarm-digit-mask inline-block h-[1.15em] overflow-hidden"
              key={part.key}
            >
              <span
                className="flex flex-col will-change-transform"
                ref={registerStack(part.key, part.digit)}
              >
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
