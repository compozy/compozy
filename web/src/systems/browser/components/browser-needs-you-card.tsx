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
const states: Record<string, string> = {
  completed: "Sign-in resolved",
  canceled: "Sign-in canceled",
  timed_out: "Request expired",
  expired: "Request expired",
  interrupted: "Sign-in interrupted",
  tab_closed: "Tab closed",
  resolved: "Sign-in resolved",
};
export function BrowserNeedsYouCard(props: BrowserNeedsYouCardProps) {
  const { request, agentName = "Agent", sessionTitle } = props;
  const active = request.status === "pending";
  const captcha = /captcha|human verification/i.test(request.reason);
  const deadline = new Date(request.deadline_at);
  return (
    <section aria-label="Browser sign-in" className="space-y-3 p-2 text-body">
      <Eyebrow className="flex items-center gap-2 text-attn">
        <Lock className="size-4" />
        {active ? "Needs you" : "Browser"}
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
              ? agentName + (captcha ? " needs human verification" : " needs you to sign in")
              : (states[request.status] ?? request.status)}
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
  const disabled = readOnly || pending;
  return (
    <div className="flex flex-wrap items-center gap-2">
      {request.status !== "tab_closed" && (
        <Button size="sm" disabled={disabled} onClick={() => onOpenTab(request.tab_id)}>
          Open tab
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
            Done signing in
          </Button>
          <Button
            variant="ghost"
            size="sm"
            disabled={disabled}
            onClick={() => onResolve("canceled")}
          >
            Cancel
          </Button>
        </>
      ) : (
        <>
          <Pill>{states[request.status] ?? request.status}</Pill>
          {onAcknowledge && (
            <Button size="sm" variant="ghost" disabled={disabled} onClick={onAcknowledge}>
              Dismiss
            </Button>
          )}
        </>
      )}
    </div>
  );
}

function SignInDeadline({ value }: { value: string }) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 15000);
    return () => window.clearInterval(timer);
  }, []);
  const minutes = Math.ceil((Date.parse(value) - now) / 60000);
  return (
    <time dateTime={value}>
      {minutes > 0 ? "Expires in " + minutes + " min" : "Deadline reached"}
    </time>
  );
}
