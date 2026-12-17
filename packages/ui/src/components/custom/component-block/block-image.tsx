import { useState, type ComponentProps } from "react";

import { AvatarImage } from "../../avatar";
import { blockImageSrc } from "./block-utils";

// Block images prefer the same-origin daemon proxy, which is CORS-free and fetches without
// credentials. Some hosted browser deployments authenticate /api with DPoP or a stream ticket
// that an <img> cannot present; when the proxy cannot load, fall back once to the original direct
// URL. The direct request keeps crossOrigin="anonymous" so it preserves the original
// credential-free loading posture (only CORS-enabled hosts then load, as before).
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
      crossOrigin={directSrc ? "anonymous" : undefined}
      onError={event => {
        setDirectSrc(src);
        onError?.(event);
      }}
    />
  );
}

export function BlockAvatarImage({
  src,
  onLoadingStatusChange,
  ...props
}: { src: string } & Omit<ComponentProps<typeof AvatarImage>, "src">) {
  const [directSrc, setDirectSrc] = useState<string | null>(null);
  const [seenSrc, setSeenSrc] = useState(src);
  if (src !== seenSrc) {
    setSeenSrc(src);
    setDirectSrc(null);
  }
  // Base UI preloads the image and reports failure through loading status rather than the DOM
  // error event (the <img> is not mounted on a failed preload with keepMounted=false).
  return (
    <AvatarImage
      {...props}
      src={directSrc ?? blockImageSrc(src)}
      crossOrigin={directSrc ? "anonymous" : undefined}
      onLoadingStatusChange={status => {
        if (status === "error") setDirectSrc(src);
        onLoadingStatusChange?.(status);
      }}
    />
  );
}
