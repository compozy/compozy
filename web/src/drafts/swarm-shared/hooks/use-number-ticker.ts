/**
 * Odometer digit-roll hook ported from AffectUI `affectui-motion/number-ticker.tsx`.
 * Starts at the current value without counting up from zero on first open (per report 18 §6.1),
 * rolls smoothly on value changes via transform only, and snaps immediately under reduced motion.
 */
import { useReducedMotionConfig } from "motion/react";
import { useEffect, useRef } from "react";

export type TickerPart =
  | { key: string; kind: "digit"; digit: number }
  | { key: string; kind: "char"; char: string };

const mod10 = (n: number) => ((n % 10) + 10) % 10;
const easeOutQuart = (t: number) => 1 - Math.pow(1 - t, 4);

function placeStack(el: HTMLElement, pos: number) {
  el.style.transform = `translateY(${(-mod10(pos) / 11) * 100}%)`;
}

export function splitFormattedNumber(text: string): TickerPart[] {
  const chars = Array.from(text);
  const parts: TickerPart[] = [];
  let digitIdx = 0;
  let staticIdx = 0;
  for (let i = chars.length - 1; i >= 0; i -= 1) {
    const char = chars[i]!;
    if (char >= "0" && char <= "9") {
      parts.unshift({ key: `d${digitIdx++}`, kind: "digit", digit: char.charCodeAt(0) - 48 });
    } else {
      parts.unshift({ key: `s${staticIdx++}`, kind: "char", char });
    }
  }
  return parts;
}

interface RollTrack {
  pos: number;
  from: number;
  to: number;
}

export function useNumberTicker(value: number, parts: readonly TickerPart[], duration = 450) {
  const reduced = useReducedMotionConfig() ?? false;
  const rolls = useRef(new Map<string, RollTrack>());
  const stacks = useRef(new Map<string, HTMLElement>());
  const prevValue = useRef<number | null>(null);

  useEffect(() => {
    const isInitial = prevValue.current === null;
    const growing = prevValue.current === null ? true : value >= prevValue.current;
    prevValue.current = value;

    const activeKeys = new Set<string>();
    for (const part of parts) {
      if (part.kind !== "digit") continue;
      activeKeys.add(part.key);
      const existing = rolls.current.get(part.key);
      if (isInitial || !existing || reduced) {
        rolls.current.set(part.key, { pos: part.digit, from: part.digit, to: part.digit });
        continue;
      }
      const delta = growing ? mod10(part.digit - existing.pos) : -mod10(existing.pos - part.digit);
      existing.from = existing.pos;
      existing.to = existing.pos + delta;
    }
    for (const key of rolls.current.keys()) {
      if (!activeKeys.has(key)) rolls.current.delete(key);
    }

    const apply = () => {
      for (const [key, roll] of rolls.current) {
        const el = stacks.current.get(key);
        if (el) placeStack(el, roll.pos);
      }
    };

    if (isInitial || reduced) {
      apply();
      return undefined;
    }

    // The transform hint lives only while a roll runs, so idle digits keep no GPU layer.
    const setHint = (hint: string) => {
      for (const el of stacks.current.values()) el.style.willChange = hint;
    };
    let raf = 0;
    const start = performance.now();
    const tick = (now: number) => {
      const progress = Math.min(1, (now - start) / duration);
      const eased = easeOutQuart(progress);
      for (const roll of rolls.current.values()) {
        roll.pos = roll.from + (roll.to - roll.from) * eased;
      }
      apply();
      if (progress < 1) raf = requestAnimationFrame(tick);
      else setHint("");
    };
    setHint("transform");
    raf = requestAnimationFrame(tick);
    return () => {
      cancelAnimationFrame(raf);
      setHint("");
    };
  }, [value, parts, duration, reduced]);

  const registerStack = (key: string, initialDigit: number) => (el: HTMLElement | null) => {
    if (!el) {
      stacks.current.delete(key);
      return;
    }
    stacks.current.set(key, el);
    const pos = rolls.current.get(key)?.pos ?? initialDigit;
    placeStack(el, pos);
  };

  return { registerStack };
}
