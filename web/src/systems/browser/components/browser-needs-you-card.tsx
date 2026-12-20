import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useState } from "react";
import { Button, Eyebrow, Pill } from "@compozy/ui";
import { Lock } from "@compozy/ui/icons";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import type { BrowserLoginRequest } from "../types";

export interface BrowserNeedsYouCardProps {
  request: BrowserLoginRequest;
  agentName?: string;
  sessionTitle?: string;
  readOnly?: boolean;
  pending?: boolean;
  onOpenTab: (id: string) => void;
  onResolve: (outcome: "completed" | "canceled") => void;
  onAcknowledge?: () => void;
}
const statesForLocale = (locale: Locale): Record<string, string> => ({
  completed: m.browser_sign_in_resolved({}, { locale }),
  canceled: m.browser_sign_in_canceled({}, { locale }),
  timed_out: m.browser_request_expired({}, { locale }),
  expired: m.browser_request_expired({}, { locale }),
  interrupted: m.browser_sign_in_interrupted({}, { locale }),
  tab_closed: m.browser_tab_closed({}, { locale }),
  resolved: m.browser_sign_in_resolved({}, { locale }),
});
export function BrowserNeedsYouCard(props: BrowserNeedsYouCardProps) {
  const locale = useLocale();

  const { request, agentName = m.browser_agent({}, { locale }), sessionTitle } = props;
  const active = request.status === "pending";
  const captcha = /captcha|human verification/i.test(request.reason);
  const deadline = new Date(request.deadline_at);
  return (
    <section
      aria-label={m.browser_browser_sign_in({}, { locale })}
      className="space-y-3 p-2 text-body"
    >
      <Eyebrow className="flex items-center gap-2 text-attn">
        <Lock className="size-4" />
        {active ? m.browser_needs_you({}, { locale }) : m.browser_browser({}, { locale })}
      </Eyebrow>
      <div className="flex items-center gap-2">
        <AgentMark
          appearance={{ avatar: "generated", seed: request.session_id }}
          label={agentName}
          size={28}
          state={active ? "needs-you" : undefined}
        />
        <div className="min-w-0">
          <p className="font-medium">
            {active
              ? captcha
                ? m.browser_agent_needs_human_verification({ agent: agentName }, { locale })
                : m.browser_agent_needs_you_to_sign_in({ agent: agentName }, { locale })
              : (statesForLocale(locale)[request.status] ?? request.status)}
          </p>
          <p className="truncate text-meta text-muted-foreground">
            {sessionTitle || request.title}
          </p>
        </div>
      </div>
      <p className="break-all text-muted-foreground">{request.url}</p>
      {active && (
        <>
          <p>{request.reason}</p>
          {Number.isFinite(deadline.valueOf()) && (
            <p className="text-meta text-muted-foreground">
              <SignInDeadline value={request.deadline_at} />
            </p>
          )}
        </>
      )}
      <LoginActions {...props} />
    </section>
  );
}

function LoginActions({
  request,
  readOnly,
  pending,
  onOpenTab,
  onResolve,
  onAcknowledge,
}: BrowserNeedsYouCardProps) {
  const locale = useLocale();

  const disabled = readOnly || pending;
  return (
    <div className="flex flex-wrap items-center gap-2">
      {request.status !== "tab_closed" && (
        <Button size="sm" disabled={disabled} onClick={() => onOpenTab(request.tab_id)}>
          {m.browser_open_tab({}, { locale })}
        </Button>
      )}
      {request.status === "pending" ? (
        <>
          <Button
            size="sm"
            variant="secondary"
            disabled={disabled}
            onClick={() => onResolve("completed")}
          >
            {m.browser_done_signing_in({}, { locale })}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            disabled={disabled}
            onClick={() => onResolve("canceled")}
          >
            {m.browser_cancel({}, { locale })}
          </Button>
        </>
      ) : (
        <>
          <Pill>{statesForLocale(locale)[request.status] ?? request.status}</Pill>
          {onAcknowledge && (
            <Button size="sm" variant="ghost" disabled={disabled} onClick={onAcknowledge}>
              {m.browser_dismiss({}, { locale })}
            </Button>
          )}
        </>
      )}
    </div>
  );
}

function SignInDeadline({ value }: { value: string }) {
  const locale = useLocale();

  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 15000);
    return () => window.clearInterval(timer);
  }, []);
  const minutes = Math.ceil((Date.parse(value) - now) / 60000);
  return (
    <time dateTime={value}>
      {minutes > 0
        ? m.browser_expires_in_minutes_min({ minutes }, { locale })
        : m.browser_deadline_reached({}, { locale })}
    </time>
  );
}
