import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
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
  const locale = useLocale();

  const known = bytes_total > 0;
  return (
    <Progress
      value={known ? Math.min(100, (bytes_downloaded * 100) / bytes_total) : null}
      className="w-full"
      aria-label={m.browser_installing_chromium({}, { locale })}
    >
      <ProgressLabel>{m.browser_installing_chromium({}, { locale })}</ProgressLabel>
      {known && (
        <ProgressValue>
          {() =>
            m.browser_done_mb_of_total_mb(
              {
                done: Math.floor(bytes_downloaded / 1048576),
                total: Math.ceil(bytes_total / 1048576),
              },
              { locale }
            )
          }
        </ProgressValue>
      )}
    </Progress>
  );
}

export function HostSetup({ cause, command }: { cause?: string; command: string }) {
  const locale = useLocale();

  return (
    <Alert variant="warning">
      <AlertTriangle />
      <AlertTitle>{m.browser_browser_needs_one_setup_step({}, { locale })}</AlertTitle>
      <AlertDescription>
        {cause} {m.browser_run_this_command_on_the_host_computer({}, { locale })}
        <div className="mt-3 flex items-center gap-2 rounded-md bg-sunken p-2">
          <code className="min-w-0 flex-1 break-words text-fg">{command}</code>
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="quiet"
                  size="icon-sm"
                  aria-label={m.browser_copy_setup_command({}, { locale })}
                  onClick={async () => {
                    try {
                      await navigator.clipboard.writeText(command);
                      toast.success(m.browser_command_copied({}, { locale }));
                    } catch {
                      toast.error(
                        m.browser_could_not_copy_the_command_select_the_text({}, { locale })
                      );
                    }
                  }}
                >
                  <Copy />
                </Button>
              }
            />
            <TooltipContent>{m.browser_copy_setup_command({}, { locale })}</TooltipContent>
          </Tooltip>
        </div>
      </AlertDescription>
    </Alert>
  );
}
