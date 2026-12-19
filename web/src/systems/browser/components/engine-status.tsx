import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Progress,
  ProgressLabel,
  ProgressValue,
  toast,
} from "@compozy/ui";
import { AlertTriangle, Copy } from "@compozy/ui/icons";

export function EngineProgress() {
  return (
    <Progress value={64} className="w-full" aria-label="Installing Chromium">
      <ProgressLabel>Installing Chromium</ProgressLabel>
      <ProgressValue>{() => "64 MB of 100 MB"}</ProgressValue>
    </Progress>
  );
}

export function HostSetup({
  cause = "AppArmor blocks user namespaces.",
  command = "compozy browser setup",
}: { cause?: string; command?: string } = {}) {
  return (
    <Alert variant="warning">
      <AlertTriangle />
      <AlertTitle>Chromium needs Linux setup</AlertTitle>
      <AlertDescription>
        {cause} Run this command on the host computer.
        <div className="mt-3 flex items-center gap-2 rounded-md bg-sunken p-2">
          <code className="min-w-0 flex-1 break-words text-fg">{command}</code>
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
        </div>
      </AlertDescription>
    </Alert>
  );
}
