import { useState, type ComponentProps } from "react";

import { AvatarImage } from "../../avatar";
import { blockImageSrc } from "./block-utils";

// Block images prefer the same-origin daemon proxy, which is CORS-free and fetches without
// credentials. Some hosted browser deployments authenticate /api with DPoP or a stream ticket
// that an <img> cannot present; when the proxy cannot load, fall back to the original direct
// URL so images with permissive hosts keep working (the pre-proxy behavior).
export function BlockImage({
  src,
  onError,
  ...props
}: { src: string } & Omit<ComponentProps<"img">, "src">) {
  const [directSrc, setDirectSrc] = useState<string | null>(null);
  const [seenSrc, setSeenSrc] = useState(src);
  if (src !== seenSrc) {
    setSeenSrc(src);
    setDirectSrc(null);
  }
  return (
    <img
      {...props}
      src={directSrc ?? blockImageSrc(src)}
      onError={event => {
        setDirectSrc(src);
        onError?.(event);
      }}
    />
  );
}

export function BlockAvatarImage({
  src,
  onError,
  ...props
}: { src: string } & Omit<ComponentProps<typeof AvatarImage>, "src">) {
  const [directSrc, setDirectSrc] = useState<string | null>(null);
  const [seenSrc, setSeenSrc] = useState(src);
  if (src !== seenSrc) {
    setSeenSrc(src);
    setDirectSrc(null);
  }
  return (
    <AvatarImage
      {...props}
      src={directSrc ?? blockImageSrc(src)}
      onError={event => {
        setDirectSrc(src);
        onError?.(event);
      }}
    />
  );
}
