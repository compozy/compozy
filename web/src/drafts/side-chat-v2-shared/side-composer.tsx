import { ArrowUp, AtSign, Paperclip, Slash, Square, X } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  InputGroup,
  InputGroupButton,
  InputGroupTextarea,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import { SessionAttachmentTile } from "@/components/assistant-ui/session-attachment-tile";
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
import type { SideChatQueuedPrompt, SideChatStagedAttachment } from "./types";

const SIDE_COMMAND_CATALOG = [
  {
    cmd: "/compact",
    label: "Compact context",
    available: true,
    note: "Ask the agent to compact its context window.",
  },
  {
    cmd: "/side",
    label: "Open side chat",
    available: false,
    note: "Side chats can't open side chats.",
  },
  {
    cmd: "/btw",
    label: "Side chat alias",
    available: false,
    note: "Side chats can't open side chats.",
  },
  {
    cmd: "/goal",
    label: "Set Goal",
    available: false,
    note: "Set Goals in the main session.",
  },
  {
    cmd: "/worktree",
    label: "Change worktree",
    available: false,
    note: "Change worktrees in the main session.",
  },
] as const;

const SAMPLE_MENTIONS = [
  "@internal/session/side.go",
  "@internal/store/globaldb/global_db_session_side.go",
  "@internal/session/derive_replace.go",
] as const;

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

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
  subagents = [],
  onOpenSubagent,
  onStopSubagent,
  queuedPrompts = [],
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
  const effectiveAgentValue = pendingSwitchAgent ?? agentName;
  const isSwitchingAgent =
    mode === "active" && pendingSwitchAgent !== null && pendingSwitchAgent !== agentName;

  const defaultPlaceholder =
    mode === "draft"
      ? "Ask a side question. The session keeps working."
      : prompting
        ? "Queue a follow-up for this side chat…"
        : "Reply in this side chat…";

  return (
    <div
      className="flex shrink-0 flex-col gap-2 border-t border-line-soft bg-canvas px-3 pt-2.5 pb-3"
      data-composer-mode={mode}
      data-testid={`side-chat-composer-${mode}`}
    >
      {/* Queued prompts strip while side turn is active */}
      {queuedPrompts.length > 0 ? (
        <div
          className="flex flex-col gap-1 rounded-md border border-line-soft bg-canvas-soft px-2.5 py-2"
          data-testid="side-composer-queue-strip"
        >
          <span className="text-micro font-medium text-subtle">
            Queued ({queuedPrompts.length})
          </span>
          {queuedPrompts.map(item => (
            <div className="flex items-center gap-2 text-small-body text-fg" key={item.id}>
              <span className="min-w-0 flex-1 truncate">{item.text}</span>
              {onRemoveQueuedPrompt ? (
                <Button
                  aria-label="Remove queued message"
                  onClick={() => onRemoveQueuedPrompt(item.id)}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                >
                  <X aria-hidden="true" className="size-3" />
                </Button>
              ) : null}
            </div>
          ))}
        </div>
      ) : null}

      {/* Agent switch refusal inline note */}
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
          {/* Staged attachments rail */}
          {attachments.length > 0 ? (
            <ul
              aria-label="Attachments"
              className="m-0 flex list-none flex-nowrap items-start gap-2 overflow-x-auto p-0 py-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
              data-testid="side-composer-attachments"
            >
              {attachments.map(att => (
                <SessionAttachmentTile
                  key={att.localId}
                  model={{
                    id: att.localId,
                    name: att.name,
                    mimeType: att.mimeType,
                    sizeLabel: formatBytes(att.bytes),
                    state: att.state,
                    retryable: att.state === "error",
                  }}
                  onRemove={() => onRemoveAttachment(att.localId)}
                />
              ))}
            </ul>
          ) : null}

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
            placeholder={placeholder ?? defaultPlaceholder}
            rows={2}
            value={text}
          />

          {/* Action row: Agent + Runtime + Subagents (active) + Attach + Dictate + MCP + Slash/@ + Send/Stop */}
          <div
            className="flex min-h-(--size-button-icon-default) min-w-0 items-end justify-between gap-2"
            data-testid="side-composer-action-row"
          >
            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
              <AgentCommandSelect
                agents={SIDE_AGENTS}
                disabled={disabled}
                onChange={next => {
                  if (next) onAgentChange(next);
                }}
                triggerTestId="side-composer-agent-select"
                value={effectiveAgentValue}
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
                levels={[0.25, 0.55, 0.8, 0.45, 0.7, 0.35]}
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

              {/* Slash commands menu */}
              <Popover open={commandsOpen} onOpenChange={setCommandsOpen}>
                <PopoverTrigger
                  render={
                    <InputGroupButton
                      aria-label="Slash commands"
                      data-testid="side-composer-commands-button"
                      disabled={disabled}
                      size="tool-icon"
                      type="button"
                    />
                  }
                >
                  <Slash aria-hidden="true" className="size-3.5" />
                </PopoverTrigger>
                <PopoverContent align="start" className="w-76 p-1.5" side="top">
                  <p className="px-2 py-1 text-micro font-medium text-subtle">Side chat commands</p>
                  {SIDE_COMMAND_CATALOG.map(item => (
                    <button
                      className={cn(
                        "flex w-full flex-col gap-0.5 rounded-md px-2 py-1.5 text-left transition-colors",
                        item.available
                          ? "text-fg hover:bg-surface-2"
                          : "cursor-not-allowed opacity-55"
                      )}
                      disabled={!item.available}
                      key={item.cmd}
                      onClick={() => {
                        onTextChange(`${item.cmd} `);
                        setCommandsOpen(false);
                      }}
                      type="button"
                    >
                      <span className="flex items-center gap-2 text-small-body">
                        <code className="font-mono font-medium">{item.cmd}</code>
                        <span className="text-muted-foreground">{item.label}</span>
                      </span>
                      <span className="text-micro text-subtle">{item.note}</span>
                    </button>
                  ))}
                </PopoverContent>
              </Popover>

              {/* @ Mentions menu */}
              <Popover open={mentionsOpen} onOpenChange={setMentionsOpen}>
                <PopoverTrigger
                  render={
                    <InputGroupButton
                      aria-label="Mention file"
                      data-testid="side-composer-mentions-button"
                      disabled={disabled}
                      size="tool-icon"
                      type="button"
                    />
                  }
                >
                  <AtSign aria-hidden="true" className="size-3.5" />
                </PopoverTrigger>
                <PopoverContent align="start" className="w-72 p-1.5" side="top">
                  <p className="px-2 py-1 text-micro font-medium text-subtle">
                    Mention workspace file
                  </p>
                  {SAMPLE_MENTIONS.map(mention => (
                    <button
                      className="flex w-full items-center rounded-md px-2 py-1.5 text-left font-mono text-mono-id text-fg hover:bg-surface-2"
                      key={mention}
                      onClick={() => {
                        onTextChange(text ? `${text} ${mention} ` : `${mention} `);
                        setMentionsOpen(false);
                      }}
                      type="button"
                    >
                      {mention}
                    </button>
                  ))}
                </PopoverContent>
              </Popover>
            </div>

            {/* Trailing Send or Stop control */}
            {prompting && !canSend ? (
              <Tooltip>
                <TooltipTrigger
                  render={
                    <InputGroupButton
                      aria-label="Stop side chat"
                      className="shrink-0 text-muted-foreground hover:bg-destructive-tint hover:text-destructive"
                      data-testid="side-composer-stop-button"
                      onClick={onStop}
                      size="send"
                      type="button"
                      variant="secondary"
                    />
                  }
                >
                  <Square aria-hidden="true" className="size-3 fill-current" />
                </TooltipTrigger>
                <TooltipContent>Stop side chat</TooltipContent>
              </Tooltip>
            ) : (
              <InputGroupButton
                aria-label={
                  mode === "draft" ? "Ask in side chat" : prompting ? "Queue reply" : "Send"
                }
                className="shrink-0"
                data-testid="side-composer-send-button"
                disabled={!canSend}
                onClick={onSend}
                size="send"
                type="button"
              >
                <ArrowUp aria-hidden="true" strokeWidth={2} />
              </InputGroupButton>
            )}
          </div>
        </div>
      </InputGroup>
    </div>
  );
}
