import { Button, cn } from "@compozy/ui";
import { Lock, MousePointerClick } from "@compozy/ui/icons";

export type BrowserStripState =
  | "idle"
  | "agent"
  | "paused"
  | "login"
  | "devtools"
  | "transfer"
  | "viewer";
export interface BrowserStripProps {
  state: BrowserStripState;
  agent: string;
  detail?: string;
  host?: string;
  pending?: boolean;
  onAction?: () => void;
  onCancel?: () => void;
}
export function BrowserControlStrip({
  state,
  agent,
  detail,
  host,
  pending,
  onAction,
  onCancel,
}: BrowserStripProps) {
  if (state === "idle") return null;
  const text = {
    agent: agent + " is driving",
    paused: "You are driving. " + agent + " is paused.",
    login: agent + " needs you to sign in" + (host ? " to " + host : ""),
    devtools: "DevTools is open. Agents are paused.",
    transfer: "Transferring control…",
    viewer: "View only",
  }[state];
  const action = {
    agent: "Take control",
    paused: "Hand back",
    login: "Done signing in",
    devtools: "Close DevTools",
    transfer: "",
    viewer: "",
  }[state];
  return (
    <div
      className={cn(
        "flex shrink-0 flex-wrap items-center gap-2 border-b border-line px-3 py-1.5 text-small-body",
        state === "agent" ? "bg-info-tint" : state === "login" ? "bg-attn-tint" : "bg-sunken"
      )}
    >
      {state === "login" && <Lock className="size-4 text-attn" />}
      {state === "agent" && <MousePointerClick className="size-4 text-info" />}
      <span role="status" className="min-w-0 flex-1 wrap-anywhere">
        <span className="font-medium">{text}</span>
        {detail && <span className="text-muted-foreground"> · {detail}</span>}
      </span>
      {action && onAction && (
        <Button
          size="sm"
          variant={state === "login" ? "primary" : "secondary"}
          disabled={pending}
          onClick={onAction}
        >
          {action}
        </Button>
      )}
      {state === "login" && onCancel && (
        <Button variant="ghost" size="sm" disabled={pending} onClick={onCancel}>
          Cancel
        </Button>
      )}
    </div>
  );
}
