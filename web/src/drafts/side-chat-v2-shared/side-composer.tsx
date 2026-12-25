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

import { SessionComposerToolbar } from "@/components/assistant-ui/session-composer-toolbar";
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
  agentDisplayLabel,
  SIDE_AGENTS,
  SIDE_RUNTIME_ACP_OPTIONS,
  SIDE_RUNTIME_MODELS,
  SIDE_RUNTIME_PROVIDERS,
} from "./fixtures";
import {
  SideComposerAttachmentsRail,
  SideComposerShortcuts,
  type SideShortcutPanel,
  SideComposerQueueStrip,
  SideComposerTrailingAction,
} from "./side-composer-parts";
import type { SideChatQueuedPrompt, SideChatStagedAttachment } from "./types";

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
  onRuntimeChange,
  onSpeedChange,
}: {
  disabled: boolean;
  effectiveAgent: string;
  isSwitchingAgent: boolean;
  runtime: RuntimeSelectorValue;
  speed: RuntimeSpeed;
  onAgentChange: (next: string) => void;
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
      {isSwitchingAgent ? null : (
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

function SideAgentSwitchNotice({
  effectiveAgent,
  agentSwitchRefusal,
  onCancelAgentSwitch,
}: Pick<SideChatComposerProps, "agentSwitchRefusal" | "onCancelAgentSwitch"> & {
  effectiveAgent: string;
}) {
  return (
    <div className="flex items-center justify-between gap-2 px-1">
      {agentSwitchRefusal ? (
        <p
          className="text-form-hint leading-snug text-destructive"
          data-testid="side-composer-agent-refusal"
          role="alert"
        >
          {agentSwitchRefusal}
        </p>
      ) : (
        <p
          className="text-form-hint text-fg-2"
          data-testid="side-composer-agent-switch-note"
          role="status"
        >
          Send to switch to {agentDisplayLabel(effectiveAgent)}.
        </p>
      )}
      {onCancelAgentSwitch ? (
        <Button onClick={onCancelAgentSwitch} size="xs" type="button" variant="ghost">
          Cancel
        </Button>
      ) : null}
    </div>
  );
}

function SideComposerSubagents({
  subagents,
  onOpenSubagent,
  onStopSubagent,
}: Pick<SideChatComposerProps, "subagents" | "onOpenSubagent" | "onStopSubagent">) {
  if (!subagents?.length) return null;
  return (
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
  pendingSwitchAgent,
  onAgentChange,
  onCancelAgentSwitch,
  agentSwitchRefusal,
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
  subagents,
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
  const [voicePhase, setVoicePhase] = useState<VoiceDictationPhase>(() => "idle");
  const [panel, setPanel] = useState<SideShortcutPanel>(() => null);

  const canSend = !disabled && (text.trim().length > 0 || attachments.length > 0);
  const effectiveAgent = pendingSwitchAgent ?? agentName;
  const isSwitchingAgent =
    mode === "active" && Boolean(pendingSwitchAgent) && pendingSwitchAgent !== agentName;

  return (
    <div
      className="flex min-w-0 shrink-0 flex-col gap-2 bg-canvas px-3 pt-2.5 pb-3"
      data-composer-mode={mode}
      data-testid={`side-chat-composer-${mode}`}
    >
      <SideComposerQueueStrip
        prompts={queuedPrompts}
        {...(disabled ? {} : { onRemove: onRemoveQueuedPrompt })}
      />

      {isSwitchingAgent ? (
        <SideAgentSwitchNotice
          effectiveAgent={effectiveAgent}
          agentSwitchRefusal={agentSwitchRefusal}
          {...(disabled ? {} : { onCancelAgentSwitch })}
        />
      ) : null}

      <InputGroup variant="composer">
        <div className="flex min-w-0 flex-col gap-2">
          <SideComposerAttachmentsRail
            attachments={attachments}
            {...(disabled ? {} : { onRemove: onRemoveAttachment })}
          />

          <InputGroupTextarea
            aria-label={mode === "draft" ? "Side chat question" : "Side chat reply"}
            className="max-h-40 min-h-10 text-body leading-relaxed text-fg"
            data-testid={`side-chat-input-${mode}`}
            disabled={disabled}
            onChange={event => {
              const next = event.target.value;
              onTextChange(next);
              if (next === "/") setPanel("commands");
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

          <SessionComposerToolbar
            testId="side-composer-action-row"
            selectors={
              <AgentAndRuntimeControls
                disabled={disabled}
                effectiveAgent={effectiveAgent}
                isSwitchingAgent={isSwitchingAgent}
                onAgentChange={onAgentChange}
                onRuntimeChange={onRuntimeChange}
                onSpeedChange={onSpeedChange}
                runtime={runtime}
                speed={speed}
              />
            }
            action={
              <SideComposerTrailingAction
                canSend={canSend}
                disabled={disabled}
                mode={mode}
                onSend={onSend}
                onStop={onStop}
                prompting={prompting}
              />
            }
          >
            {mode === "active" ? (
              <SideComposerSubagents
                subagents={subagents}
                onOpenSubagent={onOpenSubagent}
                {...(disabled ? {} : { onStopSubagent })}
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
              <TooltipContent>Attach files</TooltipContent>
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
                const dictated = "Does the index let SQLite skip the extra sort?";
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

            <SideComposerShortcuts
              disabled={disabled}
              panel={panel}
              onChange={setPanel}
              onCommand={onTextChange}
              onMention={mention => onTextChange(text ? `${text} ${mention} ` : `${mention} `)}
            />
          </SessionComposerToolbar>
        </div>
      </InputGroup>
    </div>
  );
}
