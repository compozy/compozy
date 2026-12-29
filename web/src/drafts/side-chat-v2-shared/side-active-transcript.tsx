import { useLocale } from "@compozy/i18n/react";
import { Copy, CornerUpLeft, Paperclip, RotateCcw } from "@compozy/ui/icons";

import { Button, Markdown, Pill, StateGlyph, TypingDots, toast } from "@compozy/ui";

import { AgentMark } from "@/systems/agent/components/agent-mark";
import { SubagentCard } from "@/systems/session/components/subagents/subagent-card";
import { sideChatCopy } from "@/systems/session/lib/session-side";
import { ProviderLogo } from "@/systems/settings/components/provider-logo";

import { SIDE_AGENTS, agentDisplayLabel, sideModelName } from "./fixtures-catalog";
import { HelpHint } from "./help-hint";
import type { SideChatV2Item, SideDraftTab } from "./types";

export function SideDraftBody({
  draft,
  viewer,
  onRetry,
}: {
  draft: SideDraftTab;
  viewer: boolean;
  onRetry: () => void;
}) {
  const agent = SIDE_AGENTS.find(item => item.name === draft.agentName) ?? SIDE_AGENTS[0]!;
  const appearance = (agent.appearance ?? {
    version: 1,
    avatar: "generated",
    seed: agent.name,
  }) as unknown as Parameters<typeof AgentMark>[0]["appearance"];

  if (draft.openingError) {
    return (
      <div
        className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-4"
        data-testid="side-chat-draft-failed"
      >
        <div className="mt-auto flex items-center gap-2" role="alert">
          <p className="min-w-0 flex-1 text-small-body text-pretty text-destructive">
            {draft.openingError}
          </p>
          <HelpHint content="Your draft, files and agent selection stay in this side chat." />
          {!viewer ? (
            <Button
              data-testid="side-chat-retry"
              onClick={onRetry}
              size="sm"
              type="button"
              variant="outline"
            >
              <RotateCcw aria-hidden="true" data-icon="inline-start" />
              Retry
            </Button>
          ) : null}
        </div>
      </div>
    );
  }

  return (
    <div
      className="flex min-h-0 flex-1 flex-col items-center justify-center gap-3 px-6 py-8 text-center"
      data-testid="side-chat-draft-empty"
    >
      <div className="flex items-center gap-2">
        <AgentMark
          appearance={appearance}
          label={agentDisplayLabel(draft.agentName)}
          quietIdle
          size={28}
          state="idle"
        />
      </div>
      <div className="flex max-w-full flex-col items-center gap-1.5">
        <div className="flex items-center gap-1">
          <p className="text-heading font-medium text-fg-strong">
            {draft.quotedFromMain ? "Ask about your selection" : "New side chat"}
          </p>
          <HelpHint content="Only this side chat receives your question. Choose an agent and model below." />
        </div>
        <p className="flex max-w-full items-center gap-2 text-small-body text-muted-foreground">
          <span className="truncate">{agentDisplayLabel(draft.agentName)}</span>
          <span aria-hidden="true">·</span>
          <ProviderLogo className="size-3.5 shrink-0" provider={draft.runtime.provider} />
          <span className="truncate">{sideModelName(draft.runtime.model)}</span>
        </p>
      </div>
    </div>
  );
}

export function ActiveSideTranscript({
  side,
  mainReadOnly,
  viewer,
  onOpenSubagent,
  onSendToMain,
}: {
  side: SideChatV2Item;
  mainReadOnly: boolean;
  viewer: boolean;
  onOpenSubagent: (subagentId: string) => void;
  onSendToMain: (text: string) => void;
}) {
  const locale = useLocale();
  return (
    <div
      className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 py-4"
      data-testid="side-chat-active-transcript"
    >
      {side.state === "stopped" ? (
        <div
          className="flex items-center gap-2 text-small-body text-muted-foreground"
          data-testid="side-chat-stopped-banner"
          role="status"
        >
          <StateGlyph size="sm" state="stopped" />
          <span>{sideChatCopy(locale).stoppedNote}</span>
        </div>
      ) : null}

      {side.switched_from_agent && !side.messages.some(msg => msg.switchedFromAgent) ? (
        <div className="flex items-center gap-2" data-testid="side-chat-switched-pill">
          <Pill form="plain" size="sm">
            Switched from {agentDisplayLabel(side.switched_from_agent)}
          </Pill>
        </div>
      ) : null}

      {side.messages.map(msg =>
        msg.role === "user" ? (
          <div className="flex w-full flex-col items-end gap-1.5" key={msg.id}>
            {msg.switchedFromAgent ? (
              <span className="text-micro text-subtle">
                Switched from {agentDisplayLabel(msg.switchedFromAgent)}
              </span>
            ) : null}
            <div className="flex max-w-[90%] flex-col gap-2 rounded-lg bg-surface-2 px-3.5 py-2.5 text-small-body leading-relaxed text-fg">
              <p className="whitespace-pre-wrap">{msg.text}</p>
              {msg.attachments && msg.attachments.length > 0 ? (
                <div className="flex flex-wrap gap-1.5">
                  {msg.attachments.map(att => (
                    <Pill form="plain" key={att.localId} size="sm">
                      <Paperclip aria-hidden="true" className="size-3" />
                      {att.name}
                    </Pill>
                  ))}
                </div>
              ) : null}
            </div>
          </div>
        ) : (
          <div className="group/side-msg flex min-w-0 flex-col gap-2" key={msg.id}>
            <Markdown className="text-small-body text-fg" compact="relaxed">
              {msg.text}
            </Markdown>

            {msg.subagentIds && msg.subagentIds.length > 0 ? (
              <div className="flex flex-col gap-2 pt-0.5">
                {msg.subagentIds.map(subId => {
                  const rec = side.subagents.find(item => item.view.id === subId);
                  if (!rec) return null;
                  return (
                    <SubagentCard
                      key={rec.view.id}
                      onOpen={() => onOpenSubagent(rec.view.id)}
                      subagent={rec.view}
                    />
                  );
                })}
              </div>
            ) : null}

            <div className="flex items-center gap-1 pt-0.5">
              <Button
                className="text-muted-foreground hover:text-fg"
                onClick={() => toast.message("Copied side chat reply")}
                size="xs"
                type="button"
                variant="quiet"
              >
                <Copy aria-hidden="true" data-icon="inline-start" />
                Copy
              </Button>
              {!mainReadOnly && !viewer ? (
                <Button
                  className="text-muted-foreground hover:text-fg"
                  data-testid={`send-to-main-${msg.id}`}
                  onClick={() => onSendToMain(msg.text)}
                  size="xs"
                  type="button"
                  variant="quiet"
                >
                  <CornerUpLeft aria-hidden="true" data-icon="inline-start" />
                  Send to main
                </Button>
              ) : null}
            </div>
          </div>
        )
      )}

      {side.prompting ? (
        <p className="flex items-center gap-2 text-small-body text-muted-foreground" role="status">
          <StateGlyph size="sm" state="running" />
          {agentDisplayLabel(side.agent_name)} is working
          <TypingDots />
        </p>
      ) : null}
    </div>
  );
}
