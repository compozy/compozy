import { useEffect, useState } from "react";
import { AppState } from "react-native";

import { isSuspended } from "@/data/api-error";
import type { AttachmentImage } from "@/data/sessions";

export interface AttachmentRead {
  /** Null while the bytes load. */
  image: AttachmentImage | "failed" | null;
  /** Reads a failed image again. */
  retry(): void;
}

/** Reads the bytes of one image. A read that the phone stopped in the background starts again. */
export function useAttachmentImage(
  attachmentId: string,
  load: (attachmentId: string) => Promise<AttachmentImage>
): AttachmentRead {
  const [image, setImage] = useState<AttachmentImage | "failed" | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let current = true;
    let interrupted = false;
    const read = () => {
      interrupted = false;
      load(attachmentId).then(
        loaded => current && setImage(loaded),
        (cause: unknown) => {
          if (!current) return;
          // The app left the screen, so this is not a failure. Its return reads again.
          if (isSuspended(cause) && AppState.currentState !== "active") interrupted = true;
          else setImage("failed");
        }
      );
    };
    read();
    const appState = AppState.addEventListener("change", next => {
      if (next === "active" && interrupted) read();
    });
    return () => {
      current = false;
      appState.remove();
    };
  }, [attachmentId, load, attempt]);

  const retry = () => {
    setImage(null);
    setAttempt(count => count + 1);
  };
  return { image, retry };
}
