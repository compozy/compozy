import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, cn } from "@compozy/ui";
import { Lock, MousePointerClick } from "@compozy/ui/icons";

export type BrowserStripState =
  | "idle"
  | "dormant"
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
  const locale = useLocale();

  if (state === "idle") return null;
  const text = {
    dormant: m.browser_dormant({}, { locale }),
    agent: m.browser_agent_is_driving({ agent }, { locale }),
    paused: m.browser_you_are_driving_agent_is_paused({ agent }, { locale }),
    login: host
      ? m.browser_agent_needs_you_to_sign_in_to_host({ agent, host }, { locale })
      : m.browser_agent_needs_you_to_sign_in({ agent }, { locale }),
    devtools: m.browser_devtools_is_open_agents_are_paused({}, { locale }),
    transfer: detail ?? m.browser_transferring_control({}, { locale }),
    viewer: m.browser_view_only({}, { locale }),
  }[state];
  return (
    <div
      className={cn(
        "flex shrink-0 flex-wrap items-center gap-2 border-b border-line px-3 py-1.5 text-small-body",
        state === "agent" ? "bg-info-tint" : state === "login" ? "bg-attn-tint" : "bg-sunken",
        state === "dormant" && "text-muted-foreground"
      )}
    >
      {state === "login" && <Lock className="size-4 text-attn" />}
      {state === "agent" && <MousePointerClick className="size-4 text-info" />}
      <span role="status" className="min-w-0 flex-1 wrap-anywhere">
        <span className="font-medium">{text}</span>
        {state !== "transfer" && detail && (
          <span className="text-muted-foreground"> · {detail}</span>
        )}
      </span>
      <StripActions state={state} pending={pending} onAction={onAction} onCancel={onCancel} />
    </div>
  );
}

function StripActions({ state, pending, onAction, onCancel }: Omit<BrowserStripProps, "agent">) {
  const locale = useLocale();

  if (state === "idle") return null;
  const action = {
    dormant: "",
    agent: m.browser_take_control({}, { locale }),
    paused: m.browser_hand_back({}, { locale }),
    login: m.browser_done_signing_in({}, { locale }),
    devtools: m.browser_close_devtools({}, { locale }),
    transfer: "",
    viewer: "",
  }[state];
  return (
    <>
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
          {m.browser_cancel({}, { locale })}
        </Button>
      )}
    </>
  );
}
