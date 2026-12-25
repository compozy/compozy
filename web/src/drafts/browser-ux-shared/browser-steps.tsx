/** Browser actions in the conversation. Each row says what happened and links to its page. */
import { ImageIcon } from "@compozy/ui/icons";
import { Button, Dialog, DialogContent, DialogTitle, DialogTrigger, cn } from "@compozy/ui";

import { PageImage } from "../integrated-browser-shared/checkout";
import { ToolIcon } from "../unified-tool-calls-shared/tool-icon";
import { rowAxis } from "../unified-tool-calls-shared/transcript-layout";
import { hostOf, type Page } from "./model";

export interface BrowserStep {
  id: string;
  verb: "Opened" | "Closed" | "Reopened" | "Clicked" | "Captured" | "Read";
  page: Page;
  /** What the step touched, when the page alone does not say it. */
  detail?: string;
  /** Only a page the agent asked to show differs from the default. */
  shown?: boolean;
  link?: "show" | "reopen";
  image?: "ready" | "expired";
}

function StepImage({ step }: { step: BrowserStep }) {
  if (step.image === "expired")
    return (
      <p className="ml-7 flex w-44 items-center gap-2 rounded-md border border-dashed border-line px-3 py-2.5 text-meta text-muted-foreground">
        <ImageIcon aria-hidden="true" className="size-4 shrink-0" />
        This image expired.
      </p>
    );
  return (
    <Dialog>
      <DialogTrigger
        render={
          <button
            type="button"
            aria-label={`Open the image of ${step.page.title}`}
            className="ml-7 block w-44 rounded-md transition-opacity duration-fast outline-none hover:opacity-85 focus-visible:shadow-focus-ring"
          />
        }
      >
        <PageImage />
      </DialogTrigger>
      <DialogContent className="sm:max-w-3xl">
        <DialogTitle>{step.page.title}</DialogTitle>
        <PageImage />
      </DialogContent>
    </Dialog>
  );
}

export function BrowserStepRow({
  step,
  onLink,
}: {
  step: BrowserStep;
  onLink: (step: BrowserStep) => void;
}) {
  const clicked = step.verb === "Clicked";
  return (
    <div className={cn("space-y-1.5", step.image && "pb-2")}>
      <div className={cn(rowAxis, "min-h-7 items-center py-0.5 hover:bg-hover")}>
        <ToolIcon family="browser" toolName={clicked ? "browser_act" : "browser_open"} />
        <p className="flex min-w-0 flex-1 items-baseline gap-1.5">
          <span className="shrink-0 font-medium text-fg-2">{step.verb}</span>
          <span className="min-w-0 truncate font-medium text-fg">
            {step.detail ?? step.page.title}
          </span>
          <span className="min-w-0 shrink-[3] truncate text-transcript-meta text-muted-foreground">
            {hostOf(step.page.url)}
          </span>
        </p>
        {step.link ? (
          <Button
            type="button"
            size="xs"
            variant="quiet"
            className="shrink-0"
            onClick={() => onLink(step)}
          >
            {step.link === "reopen" ? "Reopen" : "Show tab"}
          </Button>
        ) : null}
      </div>
      {step.image ? <StepImage step={step} /> : null}
    </div>
  );
}
