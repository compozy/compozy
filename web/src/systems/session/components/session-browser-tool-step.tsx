import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import type { ReactNode } from "react";

import { BrowserApiError, browserQueries, type BrowserScope } from "@/systems/browser";

import { useSessionBrowserStep } from "../hooks/use-session-browser-step";
import { browserStepHost, type BrowserToolStep } from "../lib/browser-tool-step";
import {
  BrowserStepFrame,
  BrowserStepFullImage,
  BrowserStepImage,
  type BrowserStepImageState,
} from "./session-browser-step-view";

function imageState({ data, error, refetch }: UseQueryResult<Blob>): BrowserStepImageState {
  if (data) return { status: "ready", image: data };
  if (!error) return { status: "loading" };
  // The daemon answers 404 for an image that its retention removed.
  if (error instanceof BrowserApiError && (error.status === 404 || error.status === 410))
    return { status: "expired" };
  return { status: "failed", onRetry: () => void refetch() };
}

function FullImage({ scope, id, page }: { scope: BrowserScope; id: string; page: string }) {
  return (
    <BrowserStepFullImage
      page={page}
      state={imageState(useQuery(browserQueries.artifact(scope, id)))}
    />
  );
}

function StepImage({ scope, id, page }: { scope: BrowserScope; id: string; page: string }) {
  const thumbnail = useQuery(browserQueries.thumbnail(scope, id, 480));
  return (
    <BrowserStepImage page={page} state={imageState(thumbnail)}>
      <FullImage scope={scope} id={id} page={page} />
    </BrowserStepImage>
  );
}

/** Adds the page link and the page image to the transcript line of a browser call. */
function SessionBrowserToolStep({
  step,
  images,
  children,
}: {
  step: BrowserToolStep;
  images?: ReactNode;
  children: ReactNode;
}) {
  const locale = useLocale();
  const { scope, link, pending, follow } = useSessionBrowserStep(step);
  const page =
    step.title || browserStepHost(step) || m.session_work_browser_page_image({}, { locale });
  const pageImage =
    step.artifactId && scope.workspaceId ? (
      <StepImage scope={scope} id={step.artifactId} page={page} />
    ) : undefined;
  return (
    <>
      <BrowserStepFrame link={link} pending={pending} onLink={follow} image={pageImage}>
        {children}
      </BrowserStepFrame>
      {pageImage ? null : images}
    </>
  );
}

/** A tool line. A browser call also gets its page link and its page image. */
export function SessionToolCallFrame({
  browserStep,
  images,
  children,
}: {
  browserStep: BrowserToolStep | null;
  /** The images of the output. A stored page image is the same picture and takes their place. */
  images?: ReactNode;
  children: ReactNode;
}) {
  if (!browserStep)
    return (
      <>
        {children}
        {images}
      </>
    );
  return (
    <SessionBrowserToolStep step={browserStep} images={images}>
      {children}
    </SessionBrowserToolStep>
  );
}
