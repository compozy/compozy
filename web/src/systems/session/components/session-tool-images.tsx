import type { ToolImageRef } from "@compozy/client-core";
import * as cards from "@compozy/i18n/messages/transcript_cards";
import * as m from "@compozy/i18n/messages/transcript_tools";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { formatFileSize } from "@/lib/format-file-size";

import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";
import { sessionToolImageURL } from "../lib/attachment-url";
import type { UIMessage } from "../types";
import { SessionAttachmentImagePreview } from "./session-attachment-image-preview";
import { ImageNotice } from "./session-browser-step-view";

/** One thumbnail. An image that the browser cannot read or decode becomes a notice about its file. */
function ToolImage({ image, number, src }: { image: ToolImageRef; number: number; src: string }) {
  const locale = useLocale();
  const [failed, setFailed] = useState(false);
  if (failed)
    return (
      <ImageNotice>
        <span className="min-w-0 flex-1">
          {m.transcript_tools_image_unavailable(
            { type: image.mime, size: formatFileSize(image.bytes, locale) },
            { locale }
          )}
        </span>
        <Button type="button" size="xs" variant="quiet" onClick={() => setFailed(false)}>
          {cards.transcript_cards_retry({}, { locale })}
        </Button>
      </ImageNotice>
    );
  return (
    <SessionAttachmentImagePreview
      filename={m.transcript_tools_image_name({ number }, { locale })}
      source={src}
      trigger={
        <Button
          type="button"
          variant="ghost"
          aria-label={m.transcript_tools_open_image({ number }, { locale })}
          className="h-28 w-44 overflow-hidden rounded-md border border-line-soft bg-surface-2 p-0 hover:opacity-85"
        >
          <img
            src={src}
            alt=""
            width={176}
            height={112}
            loading="lazy"
            decoding="async"
            onError={() => setFailed(true)}
            className="size-full object-cover object-top"
          />
        </Button>
      }
    />
  );
}

/** The images of a tool output under its row. Only their references travel in the transcript. */
export function SessionToolImages({ message }: { message: UIMessage }) {
  const locale = useLocale();
  const session = useSessionRuntimeRenderContext();
  const computerId = useCurrentComputerId();
  const images = message.toolResult?.images;
  if (!images || !session) return null;
  return (
    <ul
      aria-label={m.transcript_tools_images({}, { locale })}
      className="mt-1.5 mb-2 ml-8 flex min-w-0 flex-wrap gap-2"
    >
      {images.map((image, index) => (
        <li key={image.digest} className="min-w-0">
          <ToolImage
            image={image}
            number={index + 1}
            src={sessionToolImageURL(
              session.workspaceId,
              session.sessionId,
              message.id,
              image.digest,
              computerId
            )}
          />
        </li>
      ))}
    </ul>
  );
}
