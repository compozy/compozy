import * as React from "react";

import type { CodeBlockResolvedTheme } from "../../../lib/code-theme";
import { mermaidImageCache, type MermaidImage } from "../../../lib/mermaid-image-cache";

/** How far outside the screen a diagram starts to render, also inside a nested scroll container. */
const NEAR_SCREEN = "200px 0px";

/** Runs `onNear` one time, when the element is on the screen or close to it. */
function whenNearScreen(element: Element | null, onNear: () => void): () => void {
  if (!element || typeof IntersectionObserver === "undefined") {
    onNear();
    return () => {};
  }
  const observer = new IntersectionObserver(
    entries => {
      if (!entries.some(entry => entry.isIntersecting)) return;
      observer.disconnect();
      onNear();
    },
    { rootMargin: NEAR_SCREEN, scrollMargin: NEAR_SCREEN }
  );
  observer.observe(element);
  return () => observer.disconnect();
}

/** The renderer loads with the first diagram. React Compiler does not support `import()` in a hook. */
async function drawMermaidImage(code: string, theme: CodeBlockResolvedTheme) {
  const { renderMermaidImage } = await import("../../../lib/mermaid-renderer");
  return renderMermaidImage(code, theme);
}

/**
 * The picture of a finished diagram. `image` is `undefined` while the picture is on its way, and
 * `null` when the source stays on screen. A settled picture is there in the first frame after the
 * block returns to a virtual window.
 */
export function useMermaidImage(code: string, theme: CodeBlockResolvedTheme, streaming: boolean) {
  const frameRef = React.useRef<HTMLDivElement>(null);
  const [result, setResult] = React.useState<{
    code: string;
    theme: CodeBlockResolvedTheme;
    image: MermaidImage;
  } | null>(null);
  const current = result?.code === code && result.theme === theme ? result : null;
  const settled = current ? current.image : mermaidImageCache.read({ code, theme });
  const waiting = !streaming && settled === undefined;

  React.useEffect(() => {
    if (!waiting) return undefined;
    let cancelled = false;
    const settle = (image: MermaidImage) => {
      if (!cancelled) setResult({ code, theme, image });
    };
    const stopWaiting = whenNearScreen(frameRef.current, () => {
      void drawMermaidImage(code, theme)
        .then(image => {
          mermaidImageCache.write({ code, theme }, image);
          settle(image);
        })
        // The renderer did not load or took too long. The next mount tries again.
        .catch(() => settle(null));
    });
    return () => {
      cancelled = true;
      stopWaiting();
    };
  }, [code, theme, waiting]);

  const showSource = () => {
    mermaidImageCache.remove({ code, theme });
    setResult({ code, theme, image: null });
  };

  return { frameRef, image: streaming ? null : settled, showSource };
}
