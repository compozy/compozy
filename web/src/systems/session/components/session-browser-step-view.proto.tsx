import { useLocale } from "@compozy/i18n/react";
import { PageContent, ToolCallRow } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { browserStepDisplay, browserStepHost } from "../lib/browser-tool-step";
import {
  browserPageImage,
  SESSION_BROWSER_STEPS,
  type SessionBrowserStepFixture,
} from "../mocks/session-browser-fixtures";
import {
  BrowserStepFrame,
  BrowserStepFullImage,
  BrowserStepImage,
  type BrowserStepImageState,
} from "./session-browser-step-view";
import { SessionToolCallPreview } from "./session-tool-call-preview";
import { TranscriptToolIcon } from "./tool-renderers/tool-icon";

export const meta = definePrototype({
  title: "Conversation browser steps",
  spec: "browser-ux",
  surface: "S8",
  route: "/sessions/$id",
  states: [
    { id: "steps", label: "Steps" },
    { id: "loading", label: "Image loads" },
    { id: "failed", label: "Image could not load" },
    { id: "viewer", label: "No link" },
  ],
});

const image = browserPageImage();
const ignore = () => undefined;

function imageState(status: BrowserStepImageState["status"]): BrowserStepImageState {
  if (status === "ready") return { status, image };
  return status === "failed" ? { status, onRetry: ignore } : { status };
}

function Step({ step, state }: { step: SessionBrowserStepFixture; state: string }) {
  const locale = useLocale();
  const page = step.title || step.url;
  const display = browserStepDisplay(step.toolName, step.args ?? {}, page, "past", locale);
  const shown = step.image === "ready" && state !== "steps" && state !== "viewer" ? state : null;
  const status = shown === "loading" || shown === "failed" ? shown : step.image;
  const picture = status ? imageState(status) : null;
  return (
    <BrowserStepFrame
      link={state === "viewer" ? null : step.link}
      onLink={ignore}
      image={
        picture ? (
          <BrowserStepImage page={page} state={picture}>
            <BrowserStepFullImage page={page} state={picture} />
          </BrowserStepImage>
        ) : undefined
      }
    >
      <ToolCallRow
        icon={<TranscriptToolIcon tool={{ toolName: step.toolName }} kind="other" />}
        preview={
          <SessionToolCallPreview
            title={display?.fullTarget}
            detail={step.title ? browserStepHost(step) : null}
            page
          >
            {display?.target}
          </SessionToolCallPreview>
        }
        previewVariant="text"
        status="success"
        toolName={display?.verb}
      >
        <ToolCallRow.Input>{step.url}</ToolCallRow.Input>
      </ToolCallRow>
    </BrowserStepFrame>
  );
}

export default function BrowserStepPrototype({ state }: PrototypeProps) {
  return (
    <PageContent density="compact">
      {SESSION_BROWSER_STEPS.map(step => (
        <Step key={step.id} step={step} state={state} />
      ))}
    </PageContent>
  );
}
