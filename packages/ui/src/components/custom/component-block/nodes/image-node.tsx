import { useRef } from "react";
import { Avatar, AvatarFallback, AvatarImage } from "../../../avatar";
import { useBlockImage } from "../hooks/use-block-image";
import { cn } from "../../../../lib/utils";
import { BLOCK_IMAGE_REQUEST, initials, isHttpsUrl } from "../block-utils";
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
  className?: string;
  decoding?: "async";
  loading?: "lazy";
}

export function BlockImage({ src, ...props }: BlockImageProps) {
  const ref = useRef<HTMLImageElement>(null);
  const source = useBlockImage(src, ref);
  return <img {...props} {...BLOCK_IMAGE_REQUEST} ref={ref} src={source} />;
}

// The avatar root stays visible while the image loads or the initials are shown.
export function BlockAvatar({
  image,
  name,
  standalone = false,
}: {
  image?: string;
  name: string;
  standalone?: boolean;
}) {
  const ref = useRef<HTMLSpanElement>(null);
  const source = useBlockImage(isHttpsUrl(image) ? image : undefined, ref);
  return (
    <Avatar
      ref={ref}
      className={standalone ? "shrink-0" : "size-5 shrink-0 data-[size=sm]:size-5"}
      size="sm"
      title={standalone ? name : undefined}
    >
      {source ? (
        <AvatarImage {...BLOCK_IMAGE_REQUEST} alt={standalone ? name : ""} src={source} />
      ) : null}
      <AvatarFallback
        className={standalone ? "group-data-[size=sm]/avatar:text-count" : "text-count"}
      >
        {initials(name)}
      </AvatarFallback>
    </Avatar>
  );
}
