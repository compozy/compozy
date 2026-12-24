import { useEffect, useEffectEvent, useState } from "react";

export interface BrowserDisplay {
  cssWidth: number;
  cssHeight: number;
  deviceWidth: number;
  deviceHeight: number;
  dpr: number;
}

function measure(element: HTMLElement, entry?: ResizeObserverEntry): BrowserDisplay {
  const { width, height } = element.getBoundingClientRect();
  const dpr = window.devicePixelRatio || 1;
  // A transformed device preview occupies fewer pixels than its layout box.
  const pixels =
    entry && entry.contentRect.width === width && entry.contentRect.height === height
      ? entry.devicePixelContentBoxSize?.[0]
      : undefined;
  return {
    cssWidth: width,
    cssHeight: height,
    deviceWidth: pixels?.inlineSize ?? Math.round(width * dpr),
    deviceHeight: pixels?.blockSize ?? Math.round(height * dpr),
    dpr,
  };
}

function sameDisplay(a: BrowserDisplay | undefined, b: BrowserDisplay) {
  return (
    a?.dpr === b.dpr &&
    a.cssWidth === b.cssWidth &&
    a.cssHeight === b.cssHeight &&
    a.deviceWidth === b.deviceWidth &&
    a.deviceHeight === b.deviceHeight
  );
}

function subscribeToDisplay(
  element: HTMLElement,
  onDisplay: (display: BrowserDisplay) => void,
  onMeasure: (display: BrowserDisplay) => void
) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let media: MediaQueryList | undefined;
  let current: BrowserDisplay | undefined;
  const update = (entry?: ResizeObserverEntry) => {
    const next = measure(element, entry);
    clearTimeout(timer);
    if (!next.deviceWidth || !next.deviceHeight) return;
    onMeasure(next);
    if (sameDisplay(current, next)) return;
    const publish = () => {
      current = next;
      onDisplay(next);
    };
    if (current) timer = setTimeout(publish, 150);
    else publish();
  };
  const resolutionChanged = () => {
    media?.removeEventListener("change", resolutionChanged);
    media = window.matchMedia?.(`(resolution: ${window.devicePixelRatio || 1}dppx)`);
    media?.addEventListener("change", resolutionChanged);
    update();
  };
  const resized = () => update();
  const observer = new ResizeObserver(entries => update(entries[0]));
  observer.observe(element);
  window.addEventListener("resize", resized);
  resolutionChanged();
  return () => {
    clearTimeout(timer);
    observer.disconnect();
    media?.removeEventListener("change", resolutionChanged);
    window.removeEventListener("resize", resized);
  };
}

/** Returns the size after a change ends. `onMeasure` gets each size during the change. */
export function useDisplayScale(
  element: HTMLElement | null,
  onMeasure?: (display: BrowserDisplay) => void
) {
  const [display, setDisplay] = useState<BrowserDisplay>();
  const measured = useEffectEvent((next: BrowserDisplay) => onMeasure?.(next));
  useEffect(() => {
    if (!element) return;
    return subscribeToDisplay(element, setDisplay, next => measured(next));
  }, [element]);
  return display;
}
