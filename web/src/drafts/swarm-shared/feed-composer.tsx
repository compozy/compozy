/**
 * Swarm feed composer with `@` member/group autocomplete and a single paused wake-held note.
 * Ported from AffectUI `collaboration-stream-clean.tsx` and `agent-steering-clean.tsx`.
 */
import { ArrowUp, AtSign, PauseCircle, Users } from "@compozy/ui/icons";

import { Button, cn } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import {
  useMessageComposer,
  type ComposerMentionCandidate,
} from "./hooks/use-message-composer";

export interface FeedComposerProps {
  candidates: readonly ComposerMentionCandidate[];
  paused?: boolean;
  initialDraft?: string;
  defaultMenuOpen?: boolean;
  onSend: (payload: { text: string; recipients: string[]; mentions: string[] }) => void;
}

export function FeedComposer({
  candidates,
  paused = false,
  initialDraft = "",
  defaultMenuOpen = false,
  onSend,
}: FeedComposerProps) {
  const {
    inputRef,
    draft,
    menuOpen,
    memberCandidates,
    groupCandidates,
    activeIndex,
    setActiveIndex,
    updateDraft,
    insertMention,
    openMentionPicker,
    submit,
    handleKeyDown,
  } = useMessageComposer({
    candidates,
    initialDraft,
    defaultMenuOpen,
    onSend,
  });

  return (
    <div className="relative flex flex-col gap-1.5 px-3 py-2" data-slot="swarm-feed-composer">
      {paused ? (
        <div
          className="flex items-center gap-1.5 text-micro text-muted-foreground"
          data-testid="composer-paused-note"
          role="status"
        >
          <PauseCircle aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <span>The swarm is paused. Wakes are held until you resume.</span>
        </div>
      ) : null}

      {menuOpen ? (
        <div
          aria-label="Mention a member or group"
          className="absolute right-3 bottom-full left-3 z-20 mb-1.5 flex max-h-68 flex-col overflow-y-auto rounded-lg bg-popover p-1 shadow-pop"
          data-testid="composer-mention-menu"
          role="listbox"
        >
          {memberCandidates.length > 0 ? (
            <div className="flex flex-col" role="group" aria-label="Members">
              <div className="px-2 pt-1 pb-0.5 text-micro font-medium text-subtle">Members</div>
              {memberCandidates.map((candidate, index) => {
                const active = index === activeIndex;
                return (
                  <button
                    aria-selected={active}
                    className={cn(
                      "flex min-h-7.5 w-full items-center gap-2 rounded-md px-2 py-1 text-left text-small-body outline-none",
                      active ? "bg-selected text-fg-strong" : "text-fg hover:bg-hover"
                    )}
                    data-mention-option={candidate.name}
                    key={candidate.id}
                    onClick={() => insertMention(candidate)}
                    onMouseEnter={() => setActiveIndex(index)}
                    role="option"
                    type="button"
                  >
                    <AgentAvatar
                      appearance={{ avatar: "generated", seed: candidate.name }}
                      label={candidate.name}
                      quietIdle
                      size={18}
                      still
                    />
                    <span className="max-w-44 truncate font-medium">@{candidate.name}</span>
                    <span className="ml-auto truncate text-micro text-subtle">
                      {candidate.subtitle}
                    </span>
                  </button>
                );
              })}
            </div>
          ) : null}

          {groupCandidates.length > 0 ? (
            <div
              className={cn(
                "flex flex-col",
                memberCandidates.length > 0 && "mt-1 border-t border-line-soft pt-1"
              )}
              role="group"
              aria-label="Groups"
            >
              <div className="px-2 pt-0.5 pb-0.5 text-micro font-medium text-subtle">Groups</div>
              {groupCandidates.map((candidate, idx) => {
                const flatIndex = memberCandidates.length + idx;
                const active = flatIndex === activeIndex;
                return (
                  <button
                    aria-selected={active}
                    className={cn(
                      "flex min-h-7.5 w-full items-center gap-2 rounded-md px-2 py-1 text-left text-small-body outline-none",
                      active ? "bg-selected text-fg-strong" : "text-fg hover:bg-hover"
                    )}
                    data-mention-option={candidate.name}
                    key={candidate.id}
                    onClick={() => insertMention(candidate)}
                    onMouseEnter={() => setActiveIndex(flatIndex)}
                    role="option"
                    type="button"
                  >
                    <span className="grid size-4.5 place-items-center rounded-xs bg-surface-2 text-muted-foreground">
                      <Users aria-hidden="true" className="size-3" />
                    </span>
                    <span className="max-w-44 truncate font-medium">@{candidate.name}</span>
                    <span className="ml-auto truncate text-micro text-subtle tabular-nums">
                      {candidate.subtitle}
                    </span>
                  </button>
                );
              })}
            </div>
          ) : null}
        </div>
      ) : null}

      <div className="flex flex-col gap-1 rounded-lg border border-line bg-card px-2.5 py-1.5 focus-within:border-line-focus">
        <textarea
          aria-label="Message the swarm"
          className="max-h-24 min-h-6 w-full resize-none bg-transparent text-small-body leading-snug text-fg outline-none placeholder:text-subtle"
          data-testid="swarm-feed-input"
          onChange={event => updateDraft(event.target.value, event.target.selectionStart)}
          onKeyDown={handleKeyDown}
          placeholder="Message the swarm. Type @ for a member or group."
          ref={inputRef}
          rows={1}
          value={draft}
        />
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-1.5">
            <Button
              aria-expanded={menuOpen}
              aria-label="Mention a member"
              data-testid="composer-mention-trigger"
              onClick={openMentionPicker}
              size="icon-xs"
              type="button"
              variant="quiet"
            >
              <AtSign aria-hidden="true" className="size-3.5" />
            </Button>
            {!paused ? (
              <span className="text-micro text-subtle">Enter sends, Shift+Enter for newline</span>
            ) : null}
          </div>
          <Button
            aria-label="Send message"
            data-testid="swarm-feed-send"
            disabled={draft.trim().length === 0}
            onClick={submit}
            size="icon-xs"
            type="button"
            variant="primary"
          >
            <ArrowUp aria-hidden="true" className="size-3.5" />
          </Button>
        </div>
      </div>
    </div>
  );
}
