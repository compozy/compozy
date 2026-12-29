import { useState, useLayoutEffect } from "react";

export interface Size {
  width: number;
  height: number;
  /** Width of the map and the session panel together. An open panel then moves no place. */
  whole: number;
}

/** `whole` is the width of the map and of the panel beside it. Without it the map has no panel. */
export function useSize(
  ref: React.RefObject<HTMLElement | null>,
  whole?: number | null
): Size | null {
  const [size, setSize] = useState<Omit<Size, "whole"> | null>(null);
  useLayoutEffect(() => {
    const node = ref.current;
    if (!node) return;
    const read = () => {
      const { clientWidth: width, clientHeight: height } = node;
      if (width === 0 || height === 0) return;
      setSize(now => (now?.width === width && now.height === height ? now : { width, height }));
    };
    read();
    const observer = new ResizeObserver(read);
    observer.observe(node);
    return () => observer.disconnect();
  }, [ref]);
  return size && { ...size, whole: Math.max(whole ?? 0, size.width) };
}
