import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { Button, buttonVariants } from "@compozy/ui";
import { ExternalLink } from "@compozy/ui/icons";

export function RemoteLinkActivation({
  activation,
  onCancel,
  inSettings = false,
}: {
  activation: { url: string; code: string } | null;
  onCancel?: () => void;
  inSettings?: boolean;
}) {
  const locale = useLocale();

  if (!activation) return null;

  return (
    <div
      className={
        inSettings
          ? "flex flex-col gap-2 border-t border-line-soft px-4 py-3"
          : "flex flex-col gap-2"
      }
      data-testid="remote-link-activation"
    >
      <p className="text-small-body">
        {m.computers_sign_in_with_this_code_to_link_this({}, { locale })}
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <code className="font-mono font-semibold select-all">{activation.code}</code>
        <a
          className={buttonVariants({ size: "sm", variant: "outline" })}
          href={activation.url}
          rel="noreferrer"
          target="_blank"
        >
          {m.computers_open_verification_page({}, { locale })}
          <ExternalLink aria-hidden="true" />
        </a>
        {onCancel && (
          <Button onClick={onCancel} size="sm" type="button" variant="ghost">
            {m.computers_cancel({}, { locale })}
          </Button>
        )}
      </div>
    </div>
  );
}
