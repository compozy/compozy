import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { CircleHelp } from "@compozy/ui/icons";

export function HelpHint({ content }: { content: string }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={content}
            className="shrink-0 text-subtle hover:text-fg"
            size="icon-xs"
            type="button"
            variant="quiet"
          />
        }
      >
        <CircleHelp aria-hidden="true" className="size-3.5" />
      </TooltipTrigger>
      <TooltipContent className="max-w-64 text-pretty">{content}</TooltipContent>
    </Tooltip>
  );
}
