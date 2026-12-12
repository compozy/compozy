import { useState } from "react";

type CaptureSeries = readonly { readonly id: string }[];

/** The pair a compare shows: the selected image against the one before it (or after the first). */
function comparePair(selected: number, total: number): [number, number] {
  return selected > 0 ? [selected - 1, selected] : [0, Math.min(1, total - 1)];
}

/** Keep IDs, never offsets, so a streamed frame cannot switch an open viewer or selection. */
function useCaptureIndex(images: CaptureSeries, fallback: number) {
  const [id, setId] = useState<string | null>(null);
  const index = images.findIndex(image => image.id === id);
  if (id !== null && index < 0) setId(null);
  return {
    index: index < 0 ? fallback : index,
    select: (next: number) => setId(images[next]?.id ?? null),
    clear: () => setId(null),
  };
}

function useCapturePair(images: CaptureSeries) {
  const [ids, setIds] = useState<[string, string] | null>(null);
  const beforeIndex = images.findIndex(image => image.id === ids?.[0]);
  const afterIndex = images.findIndex(image => image.id === ids?.[1]);
  const pair = beforeIndex >= 0 && afterIndex >= 0 ? ids : null;
  // A pair that leaves the window must not reopen when the user pages back.
  if (ids && !pair) setIds(null);
  const choosePair = (before: number, after: number) => {
    const left = images[before];
    const right = images[after];
    if (left && right && left.id !== right.id) setIds([left.id, right.id]);
  };
  return { beforeIndex, afterIndex, pair, choosePair, clearPair: () => setIds(null) };
}

/** Viewer and selection track independent positions in the same streamed series. */
export function usePanelMediaStrip(images: CaptureSeries) {
  const viewer = useCaptureIndex(images, -1);
  const { index: selected, select: setSelected } = useCaptureIndex(images, images.length - 1);
  const { beforeIndex, afterIndex, pair, choosePair, clearPair } = useCapturePair(images);
  const isComparing = pair !== null;
  const other = selected === beforeIndex ? afterIndex : beforeIndex;
  const toggleComparison = () => {
    setSelected(selected);
    if (isComparing) clearPair();
    else choosePair(...comparePair(selected, images.length));
  };
  const selectCapture = (index: number) => {
    setSelected(index);
    if (isComparing && index !== beforeIndex && index !== afterIndex) {
      choosePair(beforeIndex, index);
    }
  };
  return {
    viewer,
    selected,
    setSelected,
    beforeIndex,
    afterIndex,
    choosePair,
    isComparing,
    pairedIndex: isComparing ? other : null,
    toggleComparison,
    selectCapture,
  };
}
