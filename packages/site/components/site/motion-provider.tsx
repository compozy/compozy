"use client";

import { LazyMotion, MotionConfig, domAnimation } from "motion/react";
import type { ReactNode } from "react";

import { useReducedMotionSafe } from "@/components/site/hooks/use-reduced-motion-safe";

/** Keep UI controls on the server motion setting until React hydrates them. */
export function SiteMotionProvider({ children }: { children: ReactNode }) {
  const reduced = useReducedMotionSafe();
  return (
    <LazyMotion features={domAnimation}>
      <MotionConfig reducedMotion={reduced ? "always" : "never"}>{children}</MotionConfig>
    </LazyMotion>
  );
}
