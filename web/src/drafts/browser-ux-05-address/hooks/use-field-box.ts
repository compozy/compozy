import { useEffect, useState } from "react";

export interface Box {
  left: number;
  width: number;
}

/** The place of the address field in the window, so that a panel lines up with it. */
export function useFieldBox(field: HTMLElement | null): Box | null {
  const [box, setBox] = useState<Box | null>(null);
  useEffect(() => {
    const surface = field?.closest("[data-slot=os-window-surface], section");
    if (!field || !surface) return;
    const measure = () => {
      const at = field.getBoundingClientRect();
      setBox({ left: at.left - surface.getBoundingClientRect().left, width: at.width });
    };
    const observer = new ResizeObserver(measure);
    observer.observe(field);
    observer.observe(surface);
    return () => observer.disconnect();
  }, [field]);
  return box;
}
