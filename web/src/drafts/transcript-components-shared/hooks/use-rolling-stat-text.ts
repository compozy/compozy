import { useEffect, useRef, useState } from "react";

import { prefersReducedMotion } from "../viz/format";

const ROLL_DURATION_MS = 720;

const NUMBER_TOKEN_RE = /\d[\d,]*(?:\.\d+)?/gu;

/** Interpolates every number in `from` toward `to`; `null` when the two strings differ in shape. */
function interpolateStatString(from: string, to: string, t: number): string | null {
  const fromMatches = [...from.matchAll(NUMBER_TOKEN_RE)];
  const toMatches = [...to.matchAll(NUMBER_TOKEN_RE)];
  if (fromMatches.length === 0 || fromMatches.length !== toMatches.length) return null;

  const fromSkeleton = from.replace(NUMBER_TOKEN_RE, "#");
  const toSkeleton = to.replace(NUMBER_TOKEN_RE, "#");
  if (fromSkeleton !== toSkeleton) return null;

  let index = 0;
  return to.replace(NUMBER_TOKEN_RE, match => {
    const startRaw = fromMatches[index]![0];
    index += 1;
    const startNum = Number(startRaw.replace(/,/gu, ""));
    const endNum = Number(match.replace(/,/gu, ""));
    if (!Number.isFinite(startNum) || !Number.isFinite(endNum)) return match;
    const current = startNum + (endNum - startNum) * t;
    const decimalPart = match.split(".")[1];
    const hasComma = match.includes(",");
    if (decimalPart) {
      const fixed = current.toFixed(decimalPart.length);
      return hasComma ? Number(fixed).toLocaleString("en-US") : fixed;
    }
    const rounded = Math.round(current);
    return hasComma ? rounded.toLocaleString("en-US") : String(rounded);
  });
}

/**
 * Rolls numeric stat text over 720 ms on updates, never on mount. A change the roll cannot
 * interpolate swaps in place and bumps `swapKey`. Every state write runs in an animation frame.
 */
export function useRollingStatText(formatted: string): { display: string; swapKey: number } {
  const prevRef = useRef(formatted);
  const [display, setDisplay] = useState(formatted);
  const [swapKey, setSwapKey] = useState(0);

  useEffect(() => {
    const previous = prevRef.current;
    if (previous === formatted) return;
    prevRef.current = formatted;

    const reduced = prefersReducedMotion();
    const swap = !reduced && interpolateStatString(previous, formatted, 0.5) === null;
    const startTime = performance.now();
    let frameId = 0;
    const step = (now: number) => {
      if (reduced || swap) {
        setDisplay(formatted);
        if (swap) setSwapKey(k => k + 1);
        return;
      }
      const progress = Math.min(1, (now - startTime) / ROLL_DURATION_MS);
      const eased = 1 - (1 - progress) ** 3;
      const next = interpolateStatString(previous, formatted, eased);
      setDisplay(next ?? formatted);
      if (progress < 1) {
        frameId = window.requestAnimationFrame(step);
      }
    };
    frameId = window.requestAnimationFrame(step);
    return () => window.cancelAnimationFrame(frameId);
  }, [formatted]);

  return { display, swapKey };
}
