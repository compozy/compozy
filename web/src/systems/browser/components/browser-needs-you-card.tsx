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
export function BrowserNeedsYouCard({
  request,
  agentName = "Agent",
  sessionTitle,
  readOnly,
  pending,
  onOpenTab,
  onResolve,
  onAcknowledge,
}: BrowserNeedsYouCardProps) {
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
              Expires <time dateTime={request.deadline_at}>{deadline.toLocaleString()}</time>
            </p>
          )}
        </>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {request.status !== "tab_closed" && (
          <Button
            size="sm"
            disabled={readOnly || pending}
            onClick={() => onOpenTab(request.tab_id)}
          >
            Open tab
          </Button>
        )}
        {active ? (
          <>
            <Button
              size="sm"
              variant="secondary"
              disabled={readOnly || pending}
              onClick={() => onResolve("completed")}
            >
              Mark resolved
            </Button>
            <Button
              variant="ghost"
              size="sm"
              disabled={readOnly || pending}
              onClick={() => onResolve("canceled")}
            >
              Cancel
            </Button>
          </>
        ) : (
          <>
            <Pill>{states[request.status] ?? request.status}</Pill>
            {onAcknowledge && (
              <Button
                size="sm"
                variant="ghost"
                disabled={readOnly || pending}
                onClick={onAcknowledge}
              >
                Dismiss
              </Button>
            )}
          </>
        )}
      </div>
    </section>
  );
}
