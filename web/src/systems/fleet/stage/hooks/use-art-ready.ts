/**
 * Holds the map back until the art of its first view is decoded, so it appears one time and
 * complete. Another place style brings other art, and then the map waits again.
 */
import { useEffect, useState, type RefObject } from "react";

/** The map stops waiting when no image arrives for this long. One lost image cannot hide it. */
const STALL_MS = 2500;
/** The longest wait, also while images still arrive. */
const LONGEST_MS = 12_000;
const ART = ".fv-world img, .fv-world image";
const BROKEN = "data-fv-broken";

type Art = HTMLImageElement | SVGImageElement;

const urlOf = (node: Art) => (node instanceof HTMLImageElement ? node.src : node.href.baseVal);

/** Decodes the picture for the element that draws it. */
function decoded(node: Art): Promise<void> {
  if ("decode" in node) return node.decode();
  const image = new Image();
  image.src = urlOf(node);
  return image.decode();
}

/** The browser draws a small icon for a broken image. The map leaves its place empty instead. */
function hideBroken(node: Art): void {
  const broken = node instanceof HTMLImageElement && node.complete && node.naturalWidth === 0;
  if (!broken) return;
  node.setAttribute(BROKEN, "");
  node.addEventListener("load", () => node.removeAttribute(BROKEN), { once: true });
}

/** `key` names the art: the map waits one time for each key. `drawn`: its art is in the page. */
export function useArtReady(
  stageRef: RefObject<HTMLElement | null>,
  key: string,
  drawn: boolean
): boolean {
  const [readyKey, setReadyKey] = useState<string | null>(null);
  const ready = readyKey === key;
  useEffect(() => {
    const stage = stageRef.current;
    if (ready || !drawn || !stage) return;
    const seen = new Map<Art, string>();
    let left = 0;
    let stall = 0;
    const show = () => setReadyKey(key);
    const wait = () => {
      window.clearTimeout(stall);
      stall = window.setTimeout(show, STALL_MS);
    };
    // A broken image counts as done. The map shows without it.
    const done = () => {
      left -= 1;
      if (left === 0) next();
      else wait();
    };
    // The page can change while it waits, so the last look must find no new art.
    const next = () => {
      const art = [...stage.querySelectorAll<Art>(ART)].filter(
        node => seen.get(node) !== urlOf(node)
      );
      if (art.length === 0) {
        show();
        return;
      }
      left = art.length;
      wait();
      for (const node of art) {
        seen.set(node, urlOf(node));
        decoded(node).then(done, () => {
          hideBroken(node);
          done();
        });
      }
    };
    const longest = window.setTimeout(show, LONGEST_MS);
    next();
    return () => {
      window.clearTimeout(stall);
      window.clearTimeout(longest);
    };
  }, [stageRef, key, drawn, ready]);
  return ready;
}
