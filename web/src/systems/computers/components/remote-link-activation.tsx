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
