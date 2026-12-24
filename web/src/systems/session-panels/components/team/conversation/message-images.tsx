import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { useTeamImages } from "../../../hooks/use-team-images";
import type { TeamImage } from "../../../lib/team-run/types";
import { PanelMediaViewer } from "../../panel-media-viewer";

function FailedImage() {
  const locale = useLocale();
  return (
    <p className="m-0 rounded-md bg-card px-3 py-2 text-meta text-muted-foreground shadow-card">
      {m.swarm_conversation_image_failed({}, { locale })}
    </p>
  );
}

export interface MessageThumbsProps {
  images: readonly TeamImage[];
  onOpen: () => void;
}

/** Small images in the chat. Each one opens the message. */
export function MessageThumbs({ images: input, onOpen }: MessageThumbsProps) {
  const locale = useLocale();
  const { images } = useTeamImages(input);
  if (images.length === 0) return null;
  return (
    <span className="flex flex-wrap gap-2">
      {images.map(image =>
        image.src ? (
          <button
            aria-label={m.swarm_conversation_open_image({ title: image.title }, { locale })}
            className="overflow-hidden rounded-md shadow-card outline-none focus-visible:shadow-focus-ring"
            key={image.id}
            onClick={onOpen}
            title={image.title}
            type="button"
          >
            <img
              alt=""
              className="h-24 w-40 object-cover object-left-top"
              decoding="async"
              loading="lazy"
              src={image.src}
            />
          </button>
        ) : (
          <FailedImage key={image.id} />
        )
      )}
    </span>
  );
}

/** The images of the open message. Each one opens at full size. */
export function MessageFigures({ images: input }: { images: readonly TeamImage[] }) {
  const locale = useLocale();
  const { images, retry } = useTeamImages(input);
  const [viewer, setViewer] = useState<number | null>(null);
  if (images.length === 0) return null;
  return (
    <>
      {images.map((image, index) => (
        <figure className="m-0 flex flex-col gap-1.5" key={image.id}>
          {image.src ? (
            <button
              aria-label={m.swarm_conversation_open_image({ title: image.title }, { locale })}
              className="block overflow-hidden rounded-lg shadow-card outline-none focus-visible:shadow-focus-ring"
              onClick={() => setViewer(index)}
              type="button"
            >
              <img
                alt={image.title}
                className="block w-full"
                decoding="async"
                loading="lazy"
                src={image.originalSrc ?? image.src}
              />
            </button>
          ) : (
            <FailedImage />
          )}
          <figcaption className="text-meta text-subtle">{image.title}</figcaption>
        </figure>
      ))}
      <PanelMediaViewer
        index={viewer ?? 0}
        items={images.map(image => ({
          id: image.id,
          src: image.originalSrc,
          caption: image.title,
        }))}
        onIndexChange={setViewer}
        onOpenChange={open => {
          if (!open) setViewer(null);
        }}
        onRetry={item => retry(item.id)}
        open={viewer !== null}
      />
    </>
  );
}
