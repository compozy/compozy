/** Who uses the page now. It shows only on a page that an agent used. */
import { Eye, Lock, MousePointerClick } from "@compozy/ui/icons";
import { Button, cn } from "@compozy/ui";

export type Control = "none" | "agent" | "you" | "you-waiting" | "sign-in" | "view-only";

export interface ControlStripProps {
  control: Control;
  agent: string;
  host?: string;
  onTake?: () => void;
  onReturn?: () => void;
  onDone?: () => void;
  onDecline?: () => void;
}

function StripText({ control, agent, host }: ControlStripProps) {
  switch (control) {
    case "agent":
      return (
        <>
          <span className="font-medium">{agent} uses this page.</span>{" "}
          <span className="text-muted-foreground">You can scroll, find, zoom and copy.</span>
        </>
      );
    case "you":
      return <span className="font-medium">You have control.</span>;
    case "you-waiting":
      return (
        <>
          <span className="font-medium">You have control.</span>{" "}
          <span className="text-muted-foreground">{agent} is waiting.</span>
        </>
      );
    case "sign-in":
      return (
        <span className="font-medium">
          {agent} needs you to sign in to {host}
        </span>
      );
    default:
      return <span className="text-muted-foreground">You can view this page only.</span>;
  }
}

export function ControlStrip(props: ControlStripProps) {
  const { control, onTake, onReturn, onDone, onDecline } = props;
  if (control === "none") return null;
  const Icon = { agent: MousePointerClick, "sign-in": Lock, "view-only": Eye }[control as string];
  return (
    <div
      className={cn(
        "flex min-h-10 shrink-0 flex-wrap items-center gap-2 border-b border-line px-3 py-1.5 text-small-body",
        control === "agent" ? "bg-info-tint" : control === "sign-in" ? "bg-attn-tint" : "bg-sunken"
      )}
    >
      {Icon ? (
        <Icon
          aria-hidden="true"
          className={cn(
            "size-4 shrink-0",
            control === "agent" && "text-info",
            control === "sign-in" && "text-attn",
            control === "view-only" && "text-subtle"
          )}
        />
      ) : null}
      <p role="status" className="min-w-0 flex-1 wrap-anywhere">
        <StripText {...props} />
      </p>
      {control === "agent" && onTake ? (
        <Button type="button" size="sm" onClick={onTake}>
          Take control
        </Button>
      ) : null}
      {(control === "you" || control === "you-waiting") && onReturn ? (
        <Button type="button" size="sm" variant="secondary" onClick={onReturn}>
          Return to agent
        </Button>
      ) : null}
      {control === "sign-in" ? (
        <>
          <Button type="button" size="sm" variant="ghost" onClick={onDecline}>
            Decline
          </Button>
          <Button type="button" size="sm" onClick={onDone}>
            Done signing in
          </Button>
        </>
      ) : null}
    </div>
  );
}
