import { cn } from "../../../../lib/utils";
import { BLOCK_IMAGE_REQUEST, blockImageSrc, isHttpsUrl } from "../block-utils";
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
      <img
        alt={alt}
        className="size-full object-cover"
        decoding="async"
        loading="lazy"
        {...BLOCK_IMAGE_REQUEST}
        src={blockImageSrc(url)}
      />
    </figure>
  );
}
