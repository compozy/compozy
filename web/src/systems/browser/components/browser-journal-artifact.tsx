import { useEffect, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button, Spinner } from "@compozy/ui";
import { SessionAttachmentImagePreview } from "@/systems/session/components/session-attachment-image-preview";
import type { BrowserScope } from "../types";
import { browserQueries } from "../lib/query-options";
import { saveBrowserFile } from "../lib/browser-download";

export function BrowserJournalArtifact({ scope, id }: { scope: BrowserScope; id: string }) {
  const result = useQuery(browserQueries.artifact(scope, id));
  if (result.isPending) return <Spinner />;
  if (result.error || !result.data)
    return (
      <Button variant="ghost" size="sm" onClick={() => void result.refetch()}>
        Retry screenshot
      </Button>
    );
  if (!result.data.type.startsWith("image/"))
    return (
      <Button variant="ghost" size="sm" onClick={() => saveBrowserFile(result.data, id)}>
        Save artifact
      </Button>
    );
  return <Screenshot image={result.data} name={id + ".png"} />;
}
function Screenshot({ image, name }: { image: Blob; name: string }) {
  const ref = useRef<HTMLImageElement>(null);
  useEffect(() => {
    const node = ref.current;
    const url = URL.createObjectURL(image);
    if (node) node.src = url;
    return () => {
      node?.removeAttribute("src");
      URL.revokeObjectURL(url);
    };
  }, [image]);
  return (
    <SessionAttachmentImagePreview
      filename={name}
      source={new File([image], name, { type: image.type })}
      trigger={
        <Button
          variant="ghost"
          aria-label="Inspect screenshot"
          className="h-auto! w-full rounded-md p-0"
        >
          <img ref={ref} alt="" className="h-auto w-full rounded-md object-contain" />
        </Button>
      }
    />
  );
}

export function BrowserJournalThumbnail({ scope, id }: { scope: BrowserScope; id: string }) {
  const small = useQuery(browserQueries.thumbnail(scope, id, 320));
  const large = useQuery(browserQueries.thumbnail(scope, id, 480));
  if (small.isPending || large.isPending) return <Spinner aria-label="Loading screenshot" />;
  if (!small.data || !large.data)
    return (
      <Button
        className="relative"
        size="sm"
        variant="secondary"
        onClick={() => {
          if (!small.data) void small.refetch();
          if (!large.data) void large.refetch();
        }}
      >
        Retry preview
      </Button>
    );
  return <ThumbnailImage small={small.data} large={large.data} />;
}

function ThumbnailImage({ small, large }: { small: Blob; large: Blob }) {
  const ref = useRef<HTMLImageElement>(null);
  useEffect(() => {
    const image = ref.current;
    if (!image) return;
    const twice = URL.createObjectURL(small);
    let triple: string;
    try {
      triple = URL.createObjectURL(large);
    } catch (error) {
      URL.revokeObjectURL(twice);
      throw error;
    }
    image.srcset = twice + " 320w, " + triple + " 480w";
    return () => {
      image.removeAttribute("srcset");
      URL.revokeObjectURL(twice);
      URL.revokeObjectURL(triple);
    };
  }, [small, large]);
  return (
    <img
      ref={ref}
      alt="Screenshot preview"
      width={160}
      sizes="160px"
      loading="lazy"
      className="size-full object-contain"
    />
  );
}
