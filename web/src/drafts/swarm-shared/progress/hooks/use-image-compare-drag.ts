/**
 * Pointer-drag, natural-size measurement, and divider-value controller for `ImageCompare`.
 * Keeps the visual stage drag synchronized with `@compozy/ui` `<Slider>`.
 */
import { useRef, useState, type PointerEvent, type SyntheticEvent } from "react";

import { clampComparePercent, type ImageDimensions } from "../image-compare-model";

export interface UseImageCompareDragOptions {
  value?: number;
  defaultValue?: number;
  onValueChange?: (nextPercent: number) => void;
}

export function useImageCompareDrag({
  value: controlledValue,
  defaultValue = 50,
  onValueChange,
}: UseImageCompareDragOptions) {
  const [innerValue, setInnerValue] = useState(() => clampComparePercent(defaultValue));
  const [dragging, setDragging] = useState(false);
  const [measuredBefore, setMeasuredBefore] = useState<ImageDimensions | null>(null);
  const [measuredAfter, setMeasuredAfter] = useState<ImageDimensions | null>(null);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const sliderContainerRef = useRef<HTMLDivElement | null>(null);

  const percent = clampComparePercent(controlledValue ?? innerValue);

  const commitValue = (next: number) => {
    const clamped = clampComparePercent(next);
    if (controlledValue === undefined) setInnerValue(clamped);
    onValueChange?.(clamped);
  };

  const updateFromClientX = (clientX: number) => {
    const rect = stageRef.current?.getBoundingClientRect();
    if (!rect || rect.width <= 0) return;
    commitValue(((clientX - rect.left) / rect.width) * 100);
  };

  const handlePointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0 && event.pointerType === "mouse") return;
    event.currentTarget.setPointerCapture(event.pointerId);
    setDragging(true);
    updateFromClientX(event.clientX);
    sliderContainerRef.current?.querySelector<HTMLElement>('[role="slider"]')?.focus({
      preventScroll: true,
    });
  };

  const handlePointerMove = (event: PointerEvent<HTMLDivElement>) => {
    if (!dragging) return;
    updateFromClientX(event.clientX);
  };

  const handlePointerEnd = (event: PointerEvent<HTMLDivElement>) => {
    if (!dragging) return;
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    setDragging(false);
  };

  const handleBeforeLoad = (event: SyntheticEvent<HTMLImageElement>) => {
    const img = event.currentTarget;
    if (img.naturalWidth > 0 && img.naturalHeight > 0) {
      setMeasuredBefore({ width: img.naturalWidth, height: img.naturalHeight });
    }
  };

  const handleAfterLoad = (event: SyntheticEvent<HTMLImageElement>) => {
    const img = event.currentTarget;
    if (img.naturalWidth > 0 && img.naturalHeight > 0) {
      setMeasuredAfter({ width: img.naturalWidth, height: img.naturalHeight });
    }
  };

  return {
    percent,
    dragging,
    stageRef,
    sliderContainerRef,
    measuredBefore,
    measuredAfter,
    commitValue,
    handlePointerDown,
    handlePointerMove,
    handlePointerEnd,
    handleBeforeLoad,
    handleAfterLoad,
  };
}
