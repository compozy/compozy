/**
 * Keyboard & pointer state for the two-band member grid (Live avatar tiles +
 * Previous compact cells) ported from AffectUI `fan-out-grid-clean.tsx`:
 * arrow keys move spatially across rows/bands, Home/End jump to bounds,
 * Enter/Space pins a member, Escape clears the pin.
 */
import { useRef, useState, type KeyboardEvent } from "react";

import type { SwarmMember } from "../../model";

export interface UseFanoutGridOptions {
  members: readonly SwarmMember[];
  initialPinnedId?: string | null;
}

const ROW_TOLERANCE_PX = 6;

export function useFanoutGrid({ members, initialPinnedId = null }: UseFanoutGridOptions) {
  const cellElementsRef = useRef<Map<string, HTMLButtonElement>>(new Map());
  const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
  const [focusedIndex, setFocusedIndex] = useState<number | null>(null);
  const [pinnedId, setPinnedId] = useState<string | null>(initialPinnedId);

  const total = members.length;
  const pinnedIndex = pinnedId ? members.findIndex(item => item.id === pinnedId) : -1;
  const activeIndex = hoveredIndex ?? (pinnedIndex >= 0 ? pinnedIndex : (focusedIndex ?? 0));
  const activeMember = total > 0 ? (members[Math.min(activeIndex, total - 1)] ?? null) : null;

  const registerCell = (memberId: string) => (el: HTMLButtonElement | null) => {
    if (el) cellElementsRef.current.set(memberId, el);
    else cellElementsRef.current.delete(memberId);
  };

  /** Finds the nearest cell in the next or previous visual row across both bands. */
  const findVerticalNeighbor = (currentIndex: number, direction: 1 | -1): number => {
    const currentMember = members[currentIndex];
    const currentEl = currentMember ? cellElementsRef.current.get(currentMember.id) : undefined;
    if (!currentEl) return Math.max(0, Math.min(total - 1, currentIndex + direction));

    const currentRect = currentEl.getBoundingClientRect();
    const currentCenterX = currentRect.left + currentRect.width / 2;

    let targetRowTop: number | null = null;
    let bestIndex = currentIndex;
    let bestDistX = Number.POSITIVE_INFINITY;

    const start = currentIndex + direction;
    for (let i = start; i >= 0 && i < total; i += direction) {
      const el = cellElementsRef.current.get(members[i]!.id);
      if (!el) continue;
      const rect = el.getBoundingClientRect();
      const deltaY = (rect.top - currentRect.top) * direction;
      if (deltaY <= ROW_TOLERANCE_PX) continue;

      if (targetRowTop === null) {
        targetRowTop = rect.top;
      } else if (Math.abs(rect.top - targetRowTop) > ROW_TOLERANCE_PX) {
        break;
      }

      const distX = Math.abs(rect.left + rect.width / 2 - currentCenterX);
      if (distX < bestDistX) {
        bestDistX = distX;
        bestIndex = i;
      }
    }
    return bestIndex;
  };

  const togglePin = (index: number) => {
    const target = members[index];
    if (!target) return;
    setPinnedId(prev => (prev === target.id ? null : target.id));
    setFocusedIndex(index);
  };

  // Bound on each cell button: roving focus, pin toggle, and clear.
  const handleGridKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (total === 0) return;
    const current = focusedIndex ?? (pinnedIndex >= 0 ? pinnedIndex : 0);

    let nextIndex: number | null = null;
    if (event.key === "ArrowRight") nextIndex = Math.min(total - 1, current + 1);
    else if (event.key === "ArrowLeft") nextIndex = Math.max(0, current - 1);
    else if (event.key === "ArrowDown") nextIndex = findVerticalNeighbor(current, 1);
    else if (event.key === "ArrowUp") nextIndex = findVerticalNeighbor(current, -1);
    else if (event.key === "Home") nextIndex = 0;
    else if (event.key === "End") nextIndex = total - 1;

    if (nextIndex !== null) {
      event.preventDefault();
      setHoveredIndex(null);
      setFocusedIndex(nextIndex);
      const nextMember = members[nextIndex];
      if (nextMember) cellElementsRef.current.get(nextMember.id)?.focus();
      return;
    }

    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      togglePin(current);
    } else if (event.key === "Escape") {
      event.preventDefault();
      setPinnedId(null);
      setHoveredIndex(null);
    }
  };

  return {
    pinnedId,
    activeIndex,
    activeMember,
    focusedIndex,
    setHoveredIndex,
    setFocusedIndex,
    registerCell,
    togglePin,
    handleGridKeyDown,
  };
}
