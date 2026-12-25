import { MotionConfig } from "motion/react";
import type { ReactNode } from "react";

import { OsShellContext, type OsShellHandle } from "../contexts/os-shell-context";
import { useOsReducedMotion } from "../hooks/use-os-reduced-motion";

export interface OsShellProviderProps {
  shell: OsShellHandle;
  children: ReactNode;
}

/**
 * Gives the shell to its subtree. React motion there follows the same preference as the document
 * CSS: the Reduce motion switch of the desktop or the setting of the system.
 */
export function OsShellProvider({ shell, children }: OsShellProviderProps) {
  return (
    <OsShellContext.Provider value={shell}>
      <OsShellMotion>{children}</OsShellMotion>
    </OsShellContext.Provider>
  );
}

function OsShellMotion({ children }: { children: ReactNode }) {
  const reduced = useOsReducedMotion();
  return <MotionConfig reducedMotion={reduced ? "always" : "user"}>{children}</MotionConfig>;
}
