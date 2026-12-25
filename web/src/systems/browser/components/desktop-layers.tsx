import {
  createContext,
  useContext,
  useState,
  type ReactNode,
  type Ref,
  type RefCallback,
} from "react";
import { createPortal } from "react-dom";
import { cn, OverlayContainerContext, useOverlayContainer } from "@compozy/ui";
import { useDesktopLayer, useSeamLayer } from "../hooks/use-desktop-layer";

/** The tab of the native page in this window. A streamed page needs no layer. */
const NativePageContext = createContext<string | undefined>(undefined);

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
  const [layer, setLayer] = useDesktopLayer(pane);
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
 * that takes the pointer sets `pointer-events-auto`. Content that does not cover the page stays in
 * its window.
 */
export function AbovePage({
  className = "z-1",
  covers = true,
  children,
}: {
  className?: string;
  covers?: boolean;
  children: ReactNode;
}) {
  const tabId = useContext(NativePageContext);
  const [pane, setPane] = useState<HTMLElement | null>(null);
  const [, setLayer] = useDesktopLayer(pane);
  if (!tabId || !covers) return children;
  return (
    <>
      <div ref={setPane} className="pointer-events-none absolute inset-0" />
      <DesktopLayer ref={setLayer} tabId={tabId} className={className}>
        {children}
      </DesktopLayer>
    </>
  );
}

/**
 * Puts the line between the windows of a split above the native page of one of them. The page
 * covers half of the line, and a pointer on that half goes to the page. The line is also above the
 * tools of the page, and below the modals of the window. The line is a new element when a native
 * page comes or goes, so `children` gives it the ref that keeps its focus.
 */
export function WindowSeamLayer({
  windowIds,
  axis,
  gap,
  children,
}: {
  windowIds: readonly string[];
  axis: "horizontal" | "vertical";
  gap: number;
  children: (line: RefCallback<HTMLElement>) => ReactNode;
}) {
  const { native, setLine, setLayer, keepFocus } = useSeamLayer(windowIds);
  if (!native) return children(keepFocus);
  const row = axis === "horizontal";
  return (
    <>
      {/* Without a key, React can keep the element of the line here, and its focus too. */}
      <div
        key="place"
        ref={setLine}
        className="shrink-0"
        style={row ? { width: gap } : { height: gap }}
      />
      {createPortal(
        <div
          ref={setLayer}
          className={cn(
            "pointer-events-none fixed z-4 flex [&>*]:pointer-events-auto",
            !row && "flex-col"
          )}
        >
          {children(keepFocus)}
        </div>,
        document.body
      )}
    </>
  );
}
