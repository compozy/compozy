import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, cn } from "@compozy/ui";
import { Lock } from "@compozy/ui/icons";
import type { BrowserStripProps } from "../hooks/use-browser-control-state";

/** What the page waits for. `BrowserControlChip` shows who has control of it. */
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
  const login = state === "login";
  const lead = !login
    ? m.browser_devtools_is_open_agents_are_paused({}, { locale })
    : host
      ? m.browser_agent_needs_you_to_sign_in_to_host({ agent, host }, { locale })
      : m.browser_agent_needs_you_to_sign_in({ agent }, { locale });
  return (
    <div
      className={cn(
        "flex min-h-10 shrink-0 flex-wrap items-center gap-2 border-b border-line px-3 py-1.5 text-small-body",
        login ? "bg-attn-tint" : "bg-sunken"
      )}
    >
      {login && <Lock aria-hidden="true" className="size-4 shrink-0 text-attn" />}
      <p role="status" className="min-w-0 flex-1 wrap-anywhere">
        <span className="font-medium">{lead}</span>
        {detail && <span className="text-muted-foreground"> {detail}</span>}
      </p>
      {login && onCancel && (
        <Button variant="ghost" size="sm" disabled={pending} onClick={onCancel}>
          {m.browser_decline({}, { locale })}
        </Button>
      )}
      {onAction && (
        <Button
          size="sm"
          variant={login ? "primary" : "secondary"}
          disabled={pending}
          onClick={onAction}
        >
          {login
            ? m.browser_done_signing_in({}, { locale })
            : m.browser_close_devtools({}, { locale })}
        </Button>
      )}
    </div>
  );
}
