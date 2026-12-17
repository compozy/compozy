import { useState, type ComponentProps } from "react";

import { AvatarImage } from "../../avatar";
import { blockImageSrc } from "./block-utils";

// Block images prefer the same-origin daemon proxy, which is CORS-free and fetches without
// credentials. Some hosted browser deployments authenticate /api with DPoP or a stream ticket
// that an <img> cannot present; when the proxy cannot load, fall back once to the original direct
// URL. crossOrigin="anonymous" is set on every render (not only on the direct fallback) so the
// credentials mode never changes across the src update: a same-origin proxy request still sends
// same-origin cookies under the "same-origin" credentials mode, while the cross-origin direct
// retry stays credential-free. Keeping the mode fixed also avoids applying crossOrigin after src
// on the same element, which Safari can race.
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
      crossOrigin="anonymous"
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
      crossOrigin="anonymous"
      src={directSrc ?? blockImageSrc(src)}
      onLoadingStatusChange={status => {
        if (status === "error") setDirectSrc(src);
        onLoadingStatusChange?.(status);
      }}
    />
  );
}
