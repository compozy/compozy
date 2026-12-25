import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogTrigger,
  Skeleton,
  Spinner,
} from "@compozy/ui";
import { ImageIcon } from "@compozy/ui/icons";
import { useEffect, useRef, type ReactNode } from "react";

import type { BrowserStepLinkKind } from "../hooks/use-session-browser-step";

/** The bytes of a stored page image, or why they are not here. */
export type BrowserStepImageState =
  | { status: "loading" }
  | { status: "ready"; image: Blob }
  | { status: "expired" }
  | { status: "failed"; onRetry: () => void };

/** Draws image bytes and releases their address when the image leaves the screen. */
export function BrowserStepPicture({
  image,
  alt,
  className,
}: {
  image: Blob;
  alt: string;
  className: string;
}) {
  const ref = useRef<HTMLImageElement>(null);
  useEffect(() => {
    const node = ref.current;
    if (!node) return;
    // oxlint-disable-next-line react-doctor/no-create-object-url-without-revoke -- this mounted image owns the URL and revokes it on unmount or image replacement.
    const url = URL.createObjectURL(image);
    node.src = url;
    return () => {
      node.removeAttribute("src");
      URL.revokeObjectURL(url);
    };
  }, [image]);
  return <img ref={ref} alt={alt} className={className} />;
}

/** The place of an image that cannot show, with the reason. */
export function ImageNotice({ children }: { children: ReactNode }) {
  return (
    <div className="flex w-fit max-w-full min-w-44 items-center gap-2 rounded-md border border-dashed border-line px-3 py-2.5 text-meta text-muted-foreground">
      <ImageIcon aria-hidden="true" className="size-4 shrink-0" />
      {children}
    </div>
  );
}

/** A page image under its step. The small image opens the full one, which `children` draws. */
export function BrowserStepImage({
  page,
  state,
  children,
}: {
  /** Names the page in the dialog title and in the accessible name. */
  page: string;
  state: BrowserStepImageState;
  children?: ReactNode;
}) {
  const locale = useLocale();
  if (state.status === "loading")
    return (
      <Skeleton
        role="status"
        aria-label={m.session_work_browser_loading_image({}, { locale })}
        className="h-28 w-44 rounded-md"
      />
    );
  if (state.status === "expired")
    return (
      <ImageNotice>
        <span className="min-w-0 flex-1">
          {m.session_work_browser_image_expired({}, { locale })}
        </span>
      </ImageNotice>
    );
  if (state.status === "failed")
    return (
      <ImageNotice>
        <span className="min-w-0 flex-1">
          {m.session_work_browser_image_failed({}, { locale })}
        </span>
        <Button type="button" size="xs" variant="quiet" onClick={state.onRetry}>
          {m.session_work_retry({}, { locale })}
        </Button>
      </ImageNotice>
    );
  return (
    <Dialog>
      <DialogTrigger
        render={
          <button
            type="button"
            aria-label={m.session_work_browser_open_image({ page }, { locale })}
            className="block w-44 cursor-pointer overflow-hidden rounded-md border border-line-soft outline-none transition-opacity duration-fast hover:opacity-85 focus-visible:shadow-focus-ring"
          />
        }
      >
        <BrowserStepPicture
          image={state.image}
          alt=""
          className="max-h-44 w-full object-cover object-top"
        />
      </DialogTrigger>
      <DialogContent className="flex max-h-[calc(100dvh-2rem)] flex-col sm:max-w-5xl">
        <DialogTitle className="shrink-0 truncate pr-8">{page}</DialogTitle>
        {children}
      </DialogContent>
    </Dialog>
  );
}

/** The full image inside the open dialog. */
export function BrowserStepFullImage({
  page,
  state,
}: {
  page: string;
  state: BrowserStepImageState;
}) {
  const locale = useLocale();
  if (state.status === "loading")
    return (
      <Spinner
        aria-label={m.session_work_browser_loading_image({}, { locale })}
        className="mx-auto my-12"
      />
    );
  if (state.status === "ready")
    return (
      <BrowserStepPicture
        image={state.image}
        alt={page}
        className="min-h-0 max-h-[70dvh] w-full object-contain"
      />
    );
  return <BrowserStepImage page={page} state={state} />;
}

/** One transcript line with the link to its page at the row end and its image below. */
export function BrowserStepFrame({
  link,
  pending,
  onLink,
  image,
  children,
}: {
  link: BrowserStepLinkKind | null;
  pending?: boolean;
  onLink: () => void;
  image?: ReactNode;
  children: ReactNode;
}) {
  const locale = useLocale();
  return (
    <div className="min-w-0" data-slot="browser-step">
      <div className="flex min-w-0 items-start gap-2">
        <div className="@container/browser-step min-w-0 flex-1">{children}</div>
        {link ? (
          <Button
            type="button"
            size="xs"
            variant="quiet"
            className="shrink-0"
            disabled={pending}
            onClick={onLink}
          >
            {link === "show"
              ? m.session_work_browser_show_tab({}, { locale })
              : link === "reopen"
                ? m.session_work_browser_reopen({}, { locale })
                : m.session_work_browser_open_new_tab({}, { locale })}
          </Button>
        ) : null}
      </div>
      {image ? <div className="mt-1.5 mb-2 ml-8">{image}</div> : null}
    </div>
  );
}
