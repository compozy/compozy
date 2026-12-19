import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { X } from "@compozy/ui/icons";
export interface BrowserNotice {
  text: string;
  label?: string;
  action?: () => void;
  dismiss?: () => void;
  dismissLabel?: string;
  pending?: boolean;
}
export function BrowserInfobar({
  text,
  label,
  action,
  dismiss,
  dismissLabel,
  pending,
}: BrowserNotice) {
  return (
    <div className="flex shrink-0 items-center gap-2 border-b border-line bg-sunken px-3 py-1 text-small-body">
      <span role="status" className="min-w-0 flex-1 wrap-anywhere">
        {text}
      </span>
      {label && action && (
        <Button variant="secondary" size="sm" disabled={pending} onClick={action}>
          {label}
        </Button>
      )}
      {dismiss &&
        (dismissLabel ? (
          <Button variant="ghost" size="sm" onClick={dismiss}>
            {dismissLabel}
          </Button>
        ) : (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="quiet"
                  size="icon-sm"
                  aria-label="Dismiss notice"
                  onClick={dismiss}
                />
              }
            >
              <X />
            </TooltipTrigger>
            <TooltipContent>Dismiss notice</TooltipContent>
          </Tooltip>
        ))}
    </div>
  );
}
