import {
  createContext,
  useContext,
  useLayoutEffect,
  useState,
  type ReactNode,
  type Ref,
} from "react";
import { createPortal } from "react-dom";
import { cn, OverlayContainerContext, useOverlayContainer } from "@compozy/ui";
import { followPane } from "../lib/desktop-place";

/** The tab of the native page in this window. A streamed page needs no layer. */
const NativePageContext = createContext<string | undefined>(undefined);

/** A layer that stays on the place of a pane of the window. */
function useLayer(pane: HTMLElement | null) {
  const [layer, setLayer] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => {
    if (layer && pane) return followPane(layer, pane);
  }, [layer, pane]);
  return [layer, setLayer] as const;
}

/**
 * The stage of a native page is on the document, and it covers the desk. Nothing inside a window
 * can be above it, so this layer is on the document too.
 */
function DesktopLayer({
  tabId,
  ref,
  className,
  children,
}: {
  tabId: string;
  ref: Ref<HTMLDivElement>;
  className: string;
  children?: ReactNode;
}) {
  return createPortal(
    <div
      ref={ref}
      data-browser-layer={tabId}
      className={cn("pointer-events-none fixed contain-paint", className)}
    >
      {children}
    </div>,
    document.body
  );
}

/** Puts the modals of a window above its native page. They still cover only their window. */
export function DesktopWindowLayer({
  nativeTabId,
  children,
}: {
  nativeTabId?: string;
  children: ReactNode;
}) {
  const pane = useOverlayContainer();
  const [layer, setLayer] = useLayer(pane);
  return (
    <NativePageContext value={nativeTabId}>
      <OverlayContainerContext value={layer ?? pane}>{children}</OverlayContainerContext>
      {nativeTabId && pane && (
        <DesktopLayer
          ref={setLayer}
          tabId={nativeTabId}
          className="z-10 [&:not(:empty)]:pointer-events-auto"
        />
      )}
    </NativePageContext>
  );
}

/**
 * Puts its content above a native page, on the place of the nearest positioned parent. Content
 * that takes the pointer sets `pointer-events-auto`.
 */
export function AbovePage({
  className = "z-1",
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  const tabId = useContext(NativePageContext);
  const [pane, setPane] = useState<HTMLElement | null>(null);
  const [, setLayer] = useLayer(pane);
  if (!tabId) return children;
  return (
    <>
      <div ref={setPane} className="pointer-events-none absolute inset-0" />
      <DesktopLayer ref={setLayer} tabId={tabId} className={className}>
        {children}
      </DesktopLayer>
    </>
  );
}
