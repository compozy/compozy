/**
 * Keyboard navigation for `MediaViewerDialog` while open:
 * Left/Right arrows step through captures, Home/End jump to first/last capture.
 */
import { useEffect } from "react";

export interface UseMediaViewerKeysOptions {
  open: boolean;
  index: number;
  total: number;
  onSelectIndex: (nextIndex: number) => void;
}

export function useMediaViewerKeys({
  open,
  index,
  total,
  onSelectIndex,
}: UseMediaViewerKeysOptions) {
  useEffect(() => {
    if (!open || total <= 1) return;
    const handleKeyDown = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      if (target?.closest("input, textarea, select, [contenteditable='true']")) return;

      if (event.key === "ArrowLeft" && index > 0) {
        event.preventDefault();
        onSelectIndex(index - 1);
      } else if (event.key === "ArrowRight" && index < total - 1) {
        event.preventDefault();
        onSelectIndex(index + 1);
      } else if (event.key === "Home" && index > 0) {
        event.preventDefault();
        onSelectIndex(0);
      } else if (event.key === "End" && index < total - 1) {
        event.preventDefault();
        onSelectIndex(total - 1);
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [open, index, total, onSelectIndex]);
}
