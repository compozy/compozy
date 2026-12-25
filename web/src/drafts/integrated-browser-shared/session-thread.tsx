import { Button } from "@compozy/ui";
import { ImageIcon, Lock } from "@compozy/ui/icons";
import { AgentTurn, TranscriptColumn, UserTurn } from "@/drafts/always-on-agents-shared/transcript";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import { PageImage } from "./checkout";
import { visit } from "./navigation";

const outcomes: Record<string, string> = {
  resolved: "You completed sign-in. Atlas can continue.",
  canceled: "You canceled sign-in. Atlas received the result.",
  expired: "The sign-in request expired after 15 minutes.",
  interrupted: "CompozyOS restarted and interrupted the sign-in request.",
};

function reply(state: string, pending: boolean) {
  if (pending) return "I need your help with the staging sign-in.";
  if (outcomes[state]) return outcomes[state];
  if (state === "no-server" || state === "idle") return "The checkout branch is ready for review.";
  return "The payment form is open. I found a spacing issue between the order total and the payment button.";
}

export function SessionThread({
  state,
  pending,
  messages,
  onReview,
}: {
  state: string;
  pending: boolean;
  messages: { id: string; text: string }[];
  onReview: () => void;
}) {
  return (
    <TranscriptColumn>
      <UserTurn>Check the payment form on mobile. Keep the order total visible.</UserTurn>
      <div className="flex items-center gap-2 text-small-body font-medium">
        <AgentMark
          appearance={{ avatar: "generated", seed: "atlas" }}
          label="Atlas"
          size={24}
          state={pending ? "needs-you" : "idle"}
          quietIdle
        />
        Atlas
      </div>
      <AgentTurn>{reply(state, pending)}</AgentTurn>
      {pending && (
        <Button className="self-start" variant="secondary" onClick={onReview}>
          <Lock />
          Review sign-in request
        </Button>
      )}
      {outcomes[state] && (
        <Button className="self-start" variant="secondary" onClick={() => visit("vault")}>
          Open Vault
        </Button>
      )}
      {["screenshot", "active", "split"].includes(state) && (
        <div className="max-w-sm space-y-2">
          <PageImage />
          <div className="flex flex-wrap items-center gap-2 text-meta text-muted-foreground">
            <ImageIcon className="size-4" />
            Checkout · 16:25
            <Button
              size="sm"
              variant="secondary"
              className="ml-auto"
              onClick={() => visit("tab", "desktop")}
            >
              Open in Browser
            </Button>
          </div>
        </div>
      )}
      {messages.map(message => (
        <UserTurn key={message.id}>{message.text}</UserTurn>
      ))}
    </TranscriptColumn>
  );
}
