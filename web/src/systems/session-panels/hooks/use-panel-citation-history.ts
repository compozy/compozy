import { useRef, useState } from "react";

/** Preserve the feed behind the trace. Moving within the trace only resets its own viewport. */
export function usePanelCitationHistory(origin: number, onClose: () => void) {
  const [path, setPath] = useState([origin]);
  const body = useRef<HTMLDivElement>(null);
  const move = (next: number[]) => {
    if (body.current) {
      body.current.scrollTop = 0;
      body.current.focus({ preventScroll: true });
    }
    setPath(next);
  };
  const back = () => (path.length > 1 ? move(path.slice(0, -1)) : onClose());
  const follow = (number: number) => move([...path, number].slice(-100));
  return { body, path, current: path.at(-1) ?? origin, back, follow };
}
