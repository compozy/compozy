import { use, useEffect, useRef, useState } from "react";
import { AvatarImage } from "../../../avatar";
import { BlockActionsContext } from "../block-context";
import { cn } from "../../../../lib/utils";
import { BLOCK_IMAGE_REQUEST, isHttpsUrl } from "../block-utils";
import type { ImageNode } from "../types";

/** `image`: an `https:` picture in a hairline frame. Any other URL draws nothing. */
export function ImageNodeView({ url, alt, aspect = "wide" }: ImageNode["props"]) {
  if (!isHttpsUrl(url)) return null;
  return (
    <figure
      className={cn(
        "m-0 overflow-hidden rounded-lg bg-surface-2/45 shadow-hairline-inset",
        aspect === "square" ? "aspect-square w-full max-w-[200px]" : "aspect-video w-full"
      )}
      data-slot="component-block-image"
    >
      <BlockImage
        alt={alt}
        className="size-full object-cover"
        decoding="async"
        loading="lazy"
        src={url}
      />
    </figure>
  );
}

interface BlockImageProps {
  src: string;
  alt: string;
  avatar?: boolean;
  className?: string;
  decoding?: "async";
  loading?: "lazy";
}

/** Resolve the host response to a short-lived image. Never retry a failed proxy request directly. */
export function BlockImage({ src, avatar, ...props }: BlockImageProps) {
  const { loadImage } = use(BlockActionsContext);
  const ref = useRef<HTMLImageElement>(null);
  const [image, setImage] = useState<{ source: string; url: string } | null>(null);
  useEffect(() => {
    if (!loadImage) return;
    const controller = new AbortController();
    let url: string | undefined;
    const load = () => {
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
      if (url) URL.revokeObjectURL(url);
    };
  }, [src, loadImage]);
  const source = !loadImage ? src : image?.source === src ? image.url : undefined;
  if (avatar)
    return source ? <AvatarImage {...props} {...BLOCK_IMAGE_REQUEST} src={source} /> : null;
  return <img {...props} {...BLOCK_IMAGE_REQUEST} ref={ref} src={source} />;
}
