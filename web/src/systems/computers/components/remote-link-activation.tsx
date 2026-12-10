import { Button, buttonVariants } from "@compozy/ui";
import { ExternalLink } from "@compozy/ui/icons";

export function RemoteLinkActivation({
  activation,
  onCancel,
}: {
  activation: { url: string; code: string };
  onCancel?: () => void;
}) {
  return (
    <div className="flex flex-col gap-2" data-testid="remote-link-activation">
      <p className="text-small-body">
        Sign in with this code to link this computer and turn on remote access.
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <code className="font-mono font-semibold select-all">{activation.code}</code>
        <a
          className={buttonVariants({ size: "sm", variant: "outline" })}
          href={activation.url}
          rel="noreferrer"
          target="_blank"
        >
          Open verification page
          <ExternalLink aria-hidden="true" />
        </a>
        {onCancel && (
          <Button onClick={onCancel} size="sm" type="button" variant="ghost">
            Cancel
          </Button>
        )}
      </div>
    </div>
  );
}
