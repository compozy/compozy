import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

  return (
    <Progress
      value={64}
      className="w-full"
      aria-label={m.browser_installing_chromium({}, { locale })}
    >
      <ProgressLabel>{m.browser_installing_chromium({}, { locale })}</ProgressLabel>
      <ProgressValue>{() => m.browser_64_mb_of_100_mb({}, { locale })}</ProgressValue>
    </Progress>
  );
}

export function HostSetup({
  cause,
  command = "compozy browser setup",
}: { cause?: string; command?: string } = {}) {
  const locale = useLocale();

  return (
    <Alert variant="warning">
      <AlertTriangle />
      <AlertTitle>{m.browser_chromium_needs_linux_setup({}, { locale })}</AlertTitle>
      <AlertDescription>
        {cause ?? m.browser_apparmor_blocks_user_namespaces({}, { locale })}{" "}
        {m.browser_run_this_command_on_the_host_computer({}, { locale })}
        <div className="mt-3 flex items-center gap-2 rounded-md bg-sunken p-2">
          <code className="min-w-0 flex-1 break-words text-fg">{command}</code>
          <Button
            variant="quiet"
            size="icon-sm"
            aria-label={m.browser_copy_setup_command({}, { locale })}
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(command);
                toast.success(m.browser_command_copied({}, { locale }));
              } catch {
                toast.error(m.browser_could_not_copy_the_command_select_the_text({}, { locale }));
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
