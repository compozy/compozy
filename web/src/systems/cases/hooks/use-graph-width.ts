import { useMeasure } from "@compozy/ui";

/** The content width of the graph view. Zero until the first measure. */
export function useGraphWidth(): [(node: HTMLDivElement | null) => void, number] {
  const [ref, bounds] = useMeasure<HTMLDivElement>();
  return [ref, bounds.width];
}
