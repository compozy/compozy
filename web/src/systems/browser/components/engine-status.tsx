import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Progress,
  ProgressLabel,
  ProgressValue,
  Tooltip,
  TooltipTrigger,
  TooltipContent,
  toast,
} from "@compozy/ui";
import { AlertTriangle, Copy } from "@compozy/ui/icons";

export function EngineProgress({
  bytes_downloaded,
  bytes_total,
}: {
  bytes_downloaded: number;
  bytes_total: number;
}) {
  const known = bytes_total > 0;
  return (
    <Progress
      value={known ? Math.min(100, (bytes_downloaded * 100) / bytes_total) : null}
      className="w-full"
      aria-label="Installing Chromium"
    >
      <ProgressLabel>Installing Chromium</ProgressLabel>
      {known && (
        <ProgressValue>
          {() =>
            Math.floor(bytes_downloaded / 1048576) +
            " MB of " +
            Math.ceil(bytes_total / 1048576) +
            " MB"
          }
        </ProgressValue>
      )}
    </Progress>
  );
}

export function HostSetup({ cause, command }: { cause?: string; command: string }) {
  return (
    <Alert variant="warning">
      <AlertTriangle />
      <AlertTitle>Browser needs one setup step</AlertTitle>
      <AlertDescription>
        {cause} Run this command on the host computer.
        <div className="mt-3 flex items-center gap-2 rounded-md bg-sunken p-2">
          <code className="min-w-0 flex-1 break-words text-fg">{command}</code>
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="quiet"
                  size="icon-sm"
                  aria-label="Copy setup command"
                  onClick={async () => {
                    try {
                      await navigator.clipboard.writeText(command);
                      toast.success("Command copied");
                    } catch {
                      toast.error("Could not copy the command. Select the text to copy it.");
                    }
                  }}
                >
                  <Copy />
                </Button>
              }
            />
            <TooltipContent>Copy setup command</TooltipContent>
          </Tooltip>
        </div>
      </AlertDescription>
    </Alert>
  );
}
