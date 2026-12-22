/** A sign-in request of a subagent, shown in the conversation of the session that started it. */
import { Button } from "@compozy/ui";

import { AgentMark } from "@/systems/agent/components/agent-mark";
import { hostOf, type Page } from "./model";

export interface SignInRequest {
  id: string;
  page: Page;
  /** The session that asks. */
  from: string;
  seed: string;
  reason: string;
  expires: string;
}

export type SignInOutcome = "pending" | "expired" | "done";

const OUTCOME: Record<Exclude<SignInOutcome, "pending">, string> = {
  expired: "The request expired. Checkout reviewer continued without this page.",
  done: "You signed in from another window. Checkout reviewer continues.",
};

export function SignInCard({
  request,
  outcome = "pending",
  readOnly,
  onOpen,
  onDecline,
}: {
  request: SignInRequest;
  outcome?: SignInOutcome;
  readOnly?: boolean;
  onOpen: () => void;
  onDecline: () => void;
}) {
  const pending = outcome === "pending";
  return (
    <section
      aria-label={`${request.from} needs you to sign in`}
      className="flex flex-wrap items-center gap-x-3 gap-y-2.5 rounded-lg border border-line bg-canvas-soft p-3 text-small-body"
    >
      <AgentMark
        appearance={{ avatar: "generated", seed: request.seed }}
        label={request.from}
        size={28}
        state={pending ? "needs-you" : "idle"}
        quietIdle
      />
      <div className="min-w-52 flex-1 space-y-0.5">
        <p className="font-medium text-fg">
          {pending
            ? `${request.from} needs you to sign in to ${hostOf(request.page.url)}`
            : `${request.from} asked you to sign in`}
        </p>
        <p className="text-meta text-pretty text-muted-foreground">
          {pending ? `${request.reason} Expires ${request.expires}.` : OUTCOME[outcome]}
        </p>
      </div>
      {pending ? (
        <div className="ml-auto flex gap-1.5">
          <Button type="button" size="sm" variant="ghost" disabled={readOnly} onClick={onDecline}>
            Decline
          </Button>
          <Button type="button" size="sm" disabled={readOnly} onClick={onOpen}>
            Open tab
          </Button>
        </div>
      ) : (
        <Button type="button" size="sm" variant="ghost" className="ml-auto" onClick={onDecline}>
          Dismiss
        </Button>
      )}
    </section>
  );
}
