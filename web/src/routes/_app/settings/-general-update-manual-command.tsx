import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Button, CopyIconButton } from "@compozy/ui";
import { Download } from "@compozy/ui/icons";

/** A manual update command shown verbatim, with a copy control and an optional package link. */
export function ManualCommand({
  command,
  download,
  testId,
}: {
  command: string;
  download?: { asset: string; url: string } | null;
  testId: string;
}) {
  const locale = useLocale();

  return (
    <span className="mt-1 flex max-w-full items-center gap-1">
      <code
        className="block w-fit max-w-full font-mono wrap-anywhere whitespace-pre-wrap text-fg"
        data-testid={testId}
      >
        {command}
      </code>
      <CopyIconButton className="text-subtle" value={command} />
      {download ? (
        <Button
          nativeButton={false}
          render={
            <a
              aria-label={m.web_routes_download_update_package(
                { asset: download.asset },
                { locale }
              )}
              data-testid="settings-page-general-update-download"
              href={download.url}
              rel="noreferrer"
              target="_blank"
            />
          }
          size="icon-xs"
          variant="ghost"
        >
          <Download aria-hidden="true" className="text-subtle" />
        </Button>
      ) : null}
    </span>
  );
}
