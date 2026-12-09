/**
 * Pointer-drag and slider synchronization for `CompareBlock`.
 */
import { useRef, useState, type PointerEvent } from "react";

export function useCompareDivider(initialPosition = 50) {
  const frameRef = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState(() => Math.max(0, Math.min(100, initialPosition)));
  const [dragging, setDragging] = useState(false);

  const updateFromClientX = (clientX: number) => {
    const rect = frameRef.current?.getBoundingClientRect();
    if (!rect || rect.width <= 0) return;
    const pct = ((clientX - rect.left) / rect.width) * 100;
    setPosition(Math.round(Math.max(0, Math.min(100, pct))));
  };

  const handlePointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return;
    event.currentTarget.setPointerCapture(event.pointerId);
    setDragging(true);
    updateFromClientX(event.clientX);
  };

  const handlePointerMove = (event: PointerEvent<HTMLDivElement>) => {
    if (!dragging) return;
    updateFromClientX(event.clientX);
  };

  const handlePointerUp = (event: PointerEvent<HTMLDivElement>) => {
    if (!dragging) return;
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    setDragging(false);
  };

  return {
    frameRef,
    position,
    setPosition,
    dragging,
    handlePointerDown,
    handlePointerMove,
    handlePointerUp,
  };
}
