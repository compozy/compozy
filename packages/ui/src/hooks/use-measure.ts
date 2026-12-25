"use client";

import * as React from "react";

export interface MeasuredBounds {
  width: number;
  height: number;
}

export type UseMeasureResult<T extends HTMLElement = HTMLElement> = readonly [
  React.RefCallback<T>,
  MeasuredBounds,
];

function observeElement(node: Element, onBounds: (bounds: MeasuredBounds) => void): () => void {
  const observer = new ResizeObserver(entries => {
    const entry = entries[0];
    if (!entry) return;
    onBounds(entry.contentRect);
  });
  observer.observe(node);
  return () => observer.disconnect();
}

/** The content box of a laid out node, as the observer reports it. A transform does not change it. */
function contentBox(node: HTMLElement): MeasuredBounds {
  const style = getComputedStyle(node);
  const pixels = (value: string) => Number.parseFloat(value) || 0;
  return {
    width: node.clientWidth - pixels(style.paddingLeft) - pixels(style.paddingRight),
    height: node.clientHeight - pixels(style.paddingTop) - pixels(style.paddingBottom),
  };
}

/**
 * The content size of the element that takes the ref. The first paint already has it. The size is
 * zero while the element has no layout.
 */
export function useMeasure<T extends HTMLElement = HTMLElement>(): UseMeasureResult<T> {
  const [bounds, setBounds] = React.useState<MeasuredBounds>({ width: 0, height: 0 });
  const [refCallback] = React.useState<React.RefCallback<T>>(() => (node: T | null) => {
    if (!node || typeof ResizeObserver === "undefined") {
      return;
    }
    const report = ({ width, height }: MeasuredBounds) => {
      setBounds(prev =>
        prev.width === width && prev.height === height ? prev : { width, height }
      );
    };
    // The observer reports after the first paint. This read belongs to the commit, so a chart
    // never paints its fallback width.
    if (node.clientWidth > 0) report(contentBox(node));
    return observeElement(node, report);
  });

  return [refCallback, bounds] as const;
}
