import { Paperclip } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  InputGroup,
  InputGroupButton,
  InputGroupTextarea,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { SessionVoiceButtonView } from "@/components/assistant-ui/session-voice-button-view";
import type { RuntimeSpeed } from "@/lib/api-contract";
import { AgentCommandSelect } from "@/systems/agent/components/agent-command-select";
import {
  RuntimeSelector,
  type RuntimeSelectorValue,
} from "@/systems/runtime/components/runtime-selector";
import type { SessionMCPResponse } from "@/systems/session/adapters/session-mcp-api";
import { MCPComposerControl } from "@/systems/session/components/mcp-composer-control";
import { SubagentComposerControl } from "@/systems/session/components/subagents/subagent-composer-control";
import { subagentCounts } from "@/systems/session/components/subagents/subagent-format";
import type { SubagentView } from "@/systems/session/components/subagents/types";
import type { SessionMCPSummary } from "@/systems/session/lib/session-mcp-view";
import type { VoiceDictationPhase } from "@/systems/session/lib/voice-dictation-types";

import {
  SIDE_AGENTS,
  SIDE_RUNTIME_ACP_OPTIONS,
  SIDE_RUNTIME_MODELS,
  SIDE_RUNTIME_PROVIDERS,
} from "./fixtures";
import {
  SideComposerAttachmentsRail,
  SideComposerCommandMenu,
  SideComposerMentionMenu,
  SideComposerQueueStrip,
  SideComposerTrailingAction,
} from "./side-composer-parts";
import type { SideChatQueuedPrompt, SideChatStagedAttachment } from "./types";

const EMPTY_SUBAGENTS: readonly SubagentView[] = [];
const EMPTY_QUEUED_PROMPTS: readonly SideChatQueuedPrompt[] = [];
const SAMPLE_VOICE_LEVELS = [0.25, 0.55, 0.8, 0.45, 0.7, 0.35] as const;

export interface SideChatComposerProps {
  mode: "draft" | "active";
  text: string;
  onTextChange: (next: string) => void;
  agentName: string;
  /** In active mode, selecting a different agent stages an in-place switch until Send. */
  pendingSwitchAgent?: string | null;
  onAgentChange: (nextAgent: string) => void;
  onCancelAgentSwitch?: () => void;
  agentSwitchRefusal?: string | null;
  runtime: RuntimeSelectorValue;
  speed: RuntimeSpeed;
  onRuntimeChange: (next: RuntimeSelectorValue, speed?: RuntimeSpeed) => void;
  onSpeedChange: (speed: RuntimeSpeed) => void;
  attachments: readonly SideChatStagedAttachment[];
  onAddSampleAttachment: () => void;
  onRemoveAttachment: (localId: string) => void;
  mcpSummary: SessionMCPSummary;
  mcpData: SessionMCPResponse;
  mcpOpen?: boolean;
  onMcpOpenChange?: (open: boolean) => void;
  onMcpCheckServer?: (serverName: string) => void;
  subagents?: readonly SubagentView[];
  onOpenSubagent?: (subagent: SubagentView) => void;
  onStopSubagent?: (subagent: SubagentView) => void;
  queuedPrompts?: readonly SideChatQueuedPrompt[];
  onRemoveQueuedPrompt?: (id: string) => void;
  prompting?: boolean;
  disabled?: boolean;
  placeholder?: string;
  onSend: () => void;
  onStop?: () => void;
}

function resolveComposerPlaceholder(mode: "draft" | "active", prompting: boolean): string {
  if (mode === "draft") return "Ask a side question. The session keeps working.";
  return prompting ? "Queue a follow-up for this side chat…" : "Reply in this side chat…";
}

function AgentAndRuntimeControls({
  disabled,
  effectiveAgent,
  isSwitchingAgent,
  runtime,
  speed,
  onAgentChange,
  onCancelAgentSwitch,
  onRuntimeChange,
  onSpeedChange,
}: {
  disabled: boolean;
  effectiveAgent: string;
  isSwitchingAgent: boolean;
  runtime: RuntimeSelectorValue;
  speed: RuntimeSpeed;
  onAgentChange: (next: string) => void;
  onCancelAgentSwitch?: () => void;
  onRuntimeChange: (next: RuntimeSelectorValue, speed?: RuntimeSpeed) => void;
  onSpeedChange: (speed: RuntimeSpeed) => void;
}) {
  return (
    <>
      <AgentCommandSelect
        agents={SIDE_AGENTS}
        disabled={disabled}
        onChange={next => {
          if (next) onAgentChange(next);
        }}
        triggerTestId="side-composer-agent-select"
        value={effectiveAgent}
        variant="composer"
      />
      {isSwitchingAgent ? (
        <div className="flex min-w-0 items-center gap-1">
          <p
            className="text-form-hint leading-snug text-fg-2"
            data-testid="side-composer-agent-switch-note"
            role="status"
          >
            Send to switch agents
          </p>
          {onCancelAgentSwitch ? (
            <Button onClick={onCancelAgentSwitch} size="xs" type="button" variant="ghost">
              Cancel
            </Button>
          ) : null}
        </div>
      ) : (
        <RuntimeSelector
          acpOptions={SIDE_RUNTIME_ACP_OPTIONS}
          disabled={disabled}
          models={SIDE_RUNTIME_MODELS}
          onChange={onRuntimeChange}
          onSpeedChange={onSpeedChange}
          providers={SIDE_RUNTIME_PROVIDERS}
          speed={speed}
          triggerTestId="side-composer-runtime-select"
          value={runtime}
          variant="composer"
        />
      )}
    </>
  );
}

/**
 * Shared Side Chat v2 composer (`_uiux.md` S2 & S3).
 *
 * Includes: Agent selector, Runtime selector (provider, model, reasoning effort, speed, ACP),
 * Subagents chip (active mode), Attachments (picker/chips, attachment-only send), Dictate,
 * MCP status/check popover, slash commands & `@` mentions, and Queue/Steer/Stop.
 *
 * HARD EXCLUSION (`_spec.md` Non-Goals & `_uiux.md` Truthful UI):
 * NEVER renders worktree/environment selector (`environmentControl`) or context usage meter (`contextControl`).
 */
export function SideChatComposer({
  mode,
  text,
  onTextChange,
  agentName,
  pendingSwitchAgent = null,
  onAgentChange,
  onCancelAgentSwitch,
  agentSwitchRefusal = null,
  runtime,
  speed,
  onRuntimeChange,
  onSpeedChange,
  attachments,
  onAddSampleAttachment,
  onRemoveAttachment,
  mcpSummary,
  mcpData,
  mcpOpen,
  onMcpOpenChange,
  onMcpCheckServer,
  subagents = EMPTY_SUBAGENTS,
  onOpenSubagent,
  onStopSubagent,
  queuedPrompts = EMPTY_QUEUED_PROMPTS,
  onRemoveQueuedPrompt,
  prompting = false,
  disabled = false,
  placeholder,
  onSend,
  onStop,
}: SideChatComposerProps) {
  const [voicePhase, setVoicePhase] = useState<VoiceDictationPhase>("idle");
  const [commandsOpen, setCommandsOpen] = useState(false);
  const [mentionsOpen, setMentionsOpen] = useState(false);

  const canSend = !disabled && (text.trim().length > 0 || attachments.length > 0);
  const effectiveAgent = pendingSwitchAgent ?? agentName;
  const isSwitchingAgent =
    mode === "active" && pendingSwitchAgent !== null && pendingSwitchAgent !== agentName;

  return (
    <div
      className="flex shrink-0 flex-col gap-2 border-t border-line-soft bg-canvas px-3 pt-2.5 pb-3"
      data-composer-mode={mode}
      data-testid={`side-chat-composer-${mode}`}
    >
      <SideComposerQueueStrip onRemove={onRemoveQueuedPrompt} prompts={queuedPrompts} />

      {agentSwitchRefusal ? (
        <p
          className="text-form-hint leading-snug text-destructive"
          data-testid="side-composer-agent-refusal"
          role="alert"
        >
          {agentSwitchRefusal}
        </p>
      ) : null}

      <InputGroup variant="composer">
        <div className="flex min-w-0 flex-col gap-2">
          <SideComposerAttachmentsRail attachments={attachments} onRemove={onRemoveAttachment} />

          <InputGroupTextarea
            aria-label={mode === "draft" ? "Side chat question" : "Side chat reply"}
            className="max-h-40 min-h-10 text-body leading-relaxed text-fg"
            data-testid={`side-chat-input-${mode}`}
            disabled={disabled}
            onChange={event => {
              const next = event.target.value;
              onTextChange(next);
              if (next === "/") setCommandsOpen(true);
            }}
            onKeyDown={event => {
              if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) return;
              event.preventDefault();
              if (canSend) onSend();
            }}
            placeholder={placeholder ?? resolveComposerPlaceholder(mode, prompting)}
            rows={2}
            value={text}
          />

          <div
            className="flex min-h-(--size-button-icon-default) min-w-0 items-end justify-between gap-2"
            data-testid="side-composer-action-row"
          >
            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
              <AgentAndRuntimeControls
                disabled={disabled}
                effectiveAgent={effectiveAgent}
                isSwitchingAgent={isSwitchingAgent}
                onAgentChange={onAgentChange}
                onCancelAgentSwitch={onCancelAgentSwitch}
                onRuntimeChange={onRuntimeChange}
                onSpeedChange={onSpeedChange}
                runtime={runtime}
                speed={speed}
              />

              {mode === "active" && subagents.length > 0 ? (
                <SubagentComposerControl
                  counts={subagentCounts(subagents)}
                  onOpen={subagent => onOpenSubagent?.(subagent)}
                  onStop={
                    onStopSubagent
                      ? subagent => {
                          onStopSubagent(subagent);
                          return Promise.resolve();
                        }
                      : undefined
                  }
                  subagents={subagents}
                />
              ) : null}

              <Tooltip>
                <TooltipTrigger
                  render={
                    <InputGroupButton
                      aria-label="Attach files"
                      data-testid="side-composer-attach-button"
                      disabled={disabled}
                      onClick={onAddSampleAttachment}
                      size="tool-icon"
                      type="button"
                    />
                  }
                >
                  <Paperclip aria-hidden="true" className="size-4" />
                </TooltipTrigger>
                <TooltipContent>Attach files (supports attachment-only send)</TooltipContent>
              </Tooltip>

              <SessionVoiceButtonView
                disabled={disabled}
                elapsedMs={12_000}
                levels={SAMPLE_VOICE_LEVELS}
                limitMs={300_000}
                onCancel={() => setVoicePhase("idle")}
                onPause={() => setVoicePhase("paused")}
                onResume={() => setVoicePhase("recording")}
                onStart={() => setVoicePhase("recording")}
                onStop={() => {
                  setVoicePhase("idle");
                  const dictated =
                    "Verify whether the composite index eliminates the temporary B-tree sort.";
                  onTextChange(text.trim() ? `${text.trimEnd()} ${dictated}` : dictated);
                }}
                phase={voicePhase}
              />

              <MCPComposerControl
                data={mcpData}
                onAction={row => onMcpCheckServer?.(row.name)}
                onOpenChange={onMcpOpenChange}
                open={mcpOpen}
                summary={mcpSummary}
              />

              <SideComposerCommandMenu
                disabled={disabled}
                onOpenChange={setCommandsOpen}
                onPick={onTextChange}
                open={commandsOpen}
              />

              <SideComposerMentionMenu
                disabled={disabled}
                onOpenChange={setMentionsOpen}
                onPick={mention => onTextChange(text ? `${text} ${mention} ` : `${mention} `)}
                open={mentionsOpen}
              />
            </div>

            <SideComposerTrailingAction
              canSend={canSend}
              mode={mode}
              onSend={onSend}
              onStop={onStop}
              prompting={prompting}
            />
          </div>
        </div>
      </InputGroup>
    </div>
  );
}
