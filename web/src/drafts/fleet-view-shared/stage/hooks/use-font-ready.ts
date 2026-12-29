import { useState, useEffect } from "react";
import { fontOf } from "../text-width";

const PROBE_SIZE = 12;

/** False until the interface font is here. Words that are measured earlier get a wrong width. */
export function useFontReady(): boolean {
  const [ready, setReady] = useState(() => document.fonts.check(fontOf(PROBE_SIZE)));
  useEffect(() => {
    if (ready) return;
    let live = true;
    const done = () => {
      if (live) setReady(true);
    };
    // Without the font the browser draws its own one, and the names must still show.
    document.fonts.load(fontOf(PROBE_SIZE)).then(done, done);
    return () => {
      live = false;
    };
  }, [ready]);
  return ready;
}
