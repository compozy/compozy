import { useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { OverlayContainerContext, useOverlayContainer } from "@compozy/ui";
import { DesktopOverlaysContext } from "../hooks/use-desktop-page";

/**
 * Opens the modals of a window with a native page above that page. The stage of the page covers
 * the desk, so no layer inside the window can be above it. The guest layer keeps this one on the
 * place of the window.
 */
export function DesktopOverlays({
  tabId,
  native,
  children,
}: {
  tabId: string;
  native: boolean;
  children: ReactNode;
}) {
  const pane = useOverlayContainer();
  const [layer, setLayer] = useState<HTMLDivElement | null>(null);
  const raised = native && pane ? layer : null;
  return (
    <>
      <DesktopOverlaysContext value={raised ? pane : null}>
        <OverlayContainerContext value={raised ?? pane}>{children}</OverlayContainerContext>
      </DesktopOverlaysContext>
      {native &&
        pane &&
        createPortal(
          <div
            ref={setLayer}
            data-browser-overlays={tabId}
            className="pointer-events-none fixed inset-0 z-10 contain-paint [&:not(:empty)]:pointer-events-auto"
          />,
          document.body
        )}
    </>
  );
}
