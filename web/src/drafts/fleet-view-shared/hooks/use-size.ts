import { useState, useLayoutEffect } from "react";

export interface Size {
  width: number;
  height: number;
  /** Width of the map and the session panel together. A panel then moves no place. */
  whole: number;
}

export function useSize(ref: React.RefObject<HTMLElement | null>): Size | null {
  const [size, setSize] = useState<Size | null>(null);
  useLayoutEffect(() => {
    const node = ref.current;
    if (!node) return;
    const read = () => {
      const { clientWidth: width, clientHeight: height } = node;
      if (width === 0 || height === 0) return;
      const whole = node.parentElement?.clientWidth ?? width;
      setSize(now =>
        now?.width === width && now.height === height && now.whole === whole
          ? now
          : { width, height, whole }
      );
    };
    read();
    const observer = new ResizeObserver(read);
    observer.observe(node);
    return () => observer.disconnect();
  }, [ref]);
  return size;
}
