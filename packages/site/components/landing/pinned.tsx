/** Shows the scroll-pinned stage on desktop when motion is allowed, and the static fallback otherwise. */
import type { ReactNode } from "react";

export function Pinned({ stage, fallback }: { stage: ReactNode; fallback: ReactNode }) {
  return (
    <>
      <div className="hidden lg:motion-safe:block">{stage}</div>
      <div className="block lg:motion-safe:hidden">{fallback}</div>
    </>
  );
}
