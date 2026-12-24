import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { Button, ImageCompare, MediaStrip, PillGroup } from "@compozy/ui";
import { ImageIcon, Maximize2 } from "@compozy/ui/icons";
import { useState } from "react";

import { useTeamImages, type TeamImageView } from "../../../hooks/use-team-images";
import { formatTeamClock } from "../../../lib/team-run/format";
import type { TeamImage } from "../../../lib/team-run/types";
import { PanelMediaViewer } from "../../panel-media-viewer";
import { MemberMark } from "../parts/member-mark";
import { SectionHead } from "../parts/section-head";

type ImageMode = "image" | "compare";

function isoTime(at: number | undefined): string | undefined {
  return at === undefined ? undefined : new Date(at).toISOString();
}

interface LargeImageProps {
  image: TeamImageView;
  comparing: boolean;
  onOpen: () => void;
}

/** One image, or the image over the one before the change. */
function LargeImage({ image, comparing, onOpen }: LargeImageProps) {
  const locale = useLocale();
  if (comparing && image.beforeSrc && image.originalSrc) {
    return (
      <ImageCompare
        after={{
          src: image.originalSrc,
          alt: m.swarm_overview_image_after_alt({ title: image.title }, { locale }),
          label: m.swarm_overview_image_after({}, { locale }),
        }}
        before={{
          src: image.beforeSrc,
          alt: m.swarm_overview_image_before_alt({ title: image.title }, { locale }),
          label: m.swarm_overview_image_before({}, { locale }),
        }}
        key={image.id}
        showHeader={false}
      />
    );
  }
  if (!image.src) {
    return (
      <p className="m-0 rounded-lg bg-card p-4 text-small-body text-muted-foreground shadow-card">
        {m.swarm_overview_image_failed({}, { locale })}
      </p>
    );
  }
  return (
    <button
      aria-label={m.swarm_overview_image_full_size({ title: image.title }, { locale })}
      className="block overflow-hidden rounded-lg shadow-card outline-none focus-visible:shadow-focus-ring"
      onClick={onOpen}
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
  );
}

function ImageCaption({ image }: { image: TeamImageView }) {
  const locale = useLocale();
  return (
    <figcaption className="flex items-center gap-2 text-meta text-muted-foreground">
      {image.member ? <MemberMark name={image.member} size={18} /> : null}
      <span className="min-w-0 truncate" title={image.title}>
        {image.member
          ? m.swarm_overview_image_by({ title: image.title, member: image.member }, { locale })
          : image.title}
      </span>
      {image.at === undefined ? null : (
        <span className="ml-auto shrink-0 text-subtle tabular-nums">
          {formatTeamClock(image.at, locale)}
        </span>
      )}
    </figcaption>
  );
}

export interface RunImagesProps {
  images: readonly TeamImage[];
  title: string;
  defaultImage?: string;
}

/** One large image with the others as a strip. It opens on the comparison when one exists. */
export function RunImages({ images: input, title, defaultImage }: RunImagesProps) {
  const locale = useLocale();
  const { images, retry } = useTeamImages(input);
  const [selected, setSelected] = useState(defaultImage);
  const [mode, setMode] = useState<ImageMode>("compare");
  const [viewer, setViewer] = useState(false);
  const index = Math.max(
    0,
    images.findIndex(item => item.id === selected)
  );
  const image = images[index];
  if (!image) return null;
  const openViewer = () => setViewer(true);
  return (
    <section aria-label={title} className="flex flex-col gap-2" data-testid="team-images">
      <SectionHead
        aside={
          <>
            {image.beforeSrc ? (
              <PillGroup
                aria-label={m.swarm_overview_image_or_comparison({}, { locale })}
                items={[
                  { value: "image", label: m.swarm_overview_image_view({}, { locale }) },
                  { value: "compare", label: m.swarm_overview_image_compare({}, { locale }) },
                ]}
                onChange={setMode}
                size="sm"
                value={mode}
              />
            ) : null}
            <Button
              aria-label={m.swarm_overview_image_full_size({ title: image.title }, { locale })}
              onClick={openViewer}
              size="icon-sm"
              type="button"
              variant="quiet"
            >
              <Maximize2 aria-hidden="true" />
            </Button>
          </>
        }
        count={images.length}
        icon={ImageIcon}
        title={title}
      />
      <figure className="m-0 flex flex-col gap-2">
        <LargeImage comparing={mode === "compare"} image={image} onOpen={openViewer} />
        <ImageCaption image={image} />
      </figure>
      {images.length > 1 ? (
        <MediaStrip
          ariaLabel={m.swarm_overview_tile_images({}, { locale })}
          items={images.map(item => ({
            id: item.id,
            src: item.src ?? undefined,
            alt: item.title,
            caption: item.title,
            timestamp: isoTime(item.at),
            state: item.src ? undefined : "error",
          }))}
          onActivateItem={openViewer}
          onRetryItem={item => retry(item.id)}
          onSelectIndex={(_next, item) => setSelected(item.id)}
          selectedIndex={index}
        />
      ) : null}
      <PanelMediaViewer
        index={index}
        items={images.map(item => ({
          id: item.id,
          src: item.originalSrc,
          caption: item.title,
        }))}
        onIndexChange={next => setSelected(images[next]?.id)}
        onOpenChange={setViewer}
        onRetry={item => retry(item.id)}
        open={viewer}
        title={title}
      />
    </section>
  );
}
