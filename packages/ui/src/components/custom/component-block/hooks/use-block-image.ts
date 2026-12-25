import { useEffect, useState, type RefObject } from "react";

import { useBlockActions } from "./use-block-context";

/** Resolve the host response to a short-lived image. Never retry a failed proxy request directly. */
export function useBlockImage(src: string | undefined, ref: RefObject<HTMLElement | null>) {
  const { loadImage } = useBlockActions();
  const [image, setImage] = useState<{ source: string; url: string } | null>(null);
  useEffect(() => {
    if (!src || !loadImage) return;
    const controller = new AbortController();
    let url: string | undefined;
    const load = () => {
      if (controller.signal.aborted) return;
      void loadImage(src, controller.signal)
        .then(blob => {
          if (controller.signal.aborted) return;
          url = URL.createObjectURL(blob);
          setImage({ source: src, url });
        })
        .catch(() => {
          // Keep the alt text or avatar fallback when the host rejects the image.
        });
    };
    let observer: IntersectionObserver | undefined;
    if (ref.current && typeof IntersectionObserver === "function") {
      observer = new IntersectionObserver(entries => {
        if (entries.some(entry => entry.isIntersecting)) {
          observer?.disconnect();
          load();
        }
      });
      observer.observe(ref.current);
    } else {
      load();
    }
    return () => {
      controller.abort();
      observer?.disconnect();
      if (url) {
        URL.revokeObjectURL(url);
        setImage(null);
      }
    };
  }, [src, loadImage, ref]);
  if (!loadImage) return src;
  return image && image.source === src ? image.url : undefined;
}
