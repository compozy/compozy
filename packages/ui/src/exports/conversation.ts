// Conversation and run surfaces: markdown, chat, tool calls.
export {
  Markdown,
  STREAMDOWN_SAFE_CONFIG,
  type MarkdownProps,
} from "../components/custom/markdown";
export {
  StreamMarkdown,
  type StreamMarkdownInlineCodeDecorator,
  type StreamMarkdownLocalLinkComponent,
  type StreamMarkdownProps,
} from "../components/custom/stream-markdown";
export { MarkdownAnchor } from "../components/custom/markdown-prose-parts";
export {
  composeMarkdownSlots,
  type MarkdownSlotPlacement,
  type StreamMarkdownSlot,
  type StreamMarkdownSlots,
} from "../components/custom/markdown-slots";
export { DescriptionCard, type DescriptionCardProps } from "../components/custom/description-card";
export {
  RUN_STATUS_LABEL,
  RUN_STATUS_TONE,
  RunCard,
  type RunCardProps,
  type RunCardStatus,
  type RunCardWarning,
  type RunCardWarningTone,
} from "../components/custom/run-card";
export { AgentAvatar, type AgentAvatarProps } from "../components/custom/agent-avatar";
export { AGENT_AVATAR_STATE_LABEL, agentAvatarStateLabels } from "../lib/agent-avatar";
export type {
  AgentAvatarAppearance,
  AgentAvatarBackground,
  AgentAvatarState,
} from "@compozy/client-core/identity";
export {
  OwnerAvatar,
  type OwnerAvatarProps,
  type OwnerAvatarSize,
} from "../components/custom/owner-avatar";
export {
  TranscriptDisclosure,
  type TranscriptDisclosureProps,
} from "../components/custom/transcript-disclosure";
export {
  ToolCallRow,
  type ToolCallRowProps,
  type ToolCallRowSectionProps,
  type ToolCallStatus,
} from "../components/custom/tool-call-row";
export {
  DiffCard,
  type DiffCardLine,
  type DiffCardLineKind,
  type DiffCardProps,
} from "../components/custom/diff-card";
export {
  ToolCallStatusIcon,
  type ToolCallStatusIconProps,
} from "../components/custom/tool-call-status-icon";
export { Marker, MarkerMeta, type MarkerProps, type MarkerTone } from "../components/custom/marker";
export { Receipt, type ReceiptProps, type ReceiptTone } from "../components/custom/receipt";
export {
  ChoiceFree,
  ChoiceFreeBar,
  ChoiceFreeTextarea,
  ChoiceHint,
  ChoiceKey,
  ChoiceList,
  ChoiceRow,
} from "../components/custom/choice";
export { TypingDots, type TypingDotsProps } from "../components/custom/typing-dots";
export {
  CodeBlock,
  CopyIconButton,
  type CodeBlockDensity,
  type CodeBlockHighlightState,
  type CodeBlockProps,
  type CopyIconButtonProps,
} from "../components/custom/code-block";
export { useOverflowFocus } from "../components/custom/hooks/use-overflow-focus";
export {
  COMPOZY_CODE_DEFAULT_THEME,
  COMPOZY_CODE_SUPPORTED_LANGUAGES,
  COMPOZY_CODE_THEMES,
  normalizeCompozyCodeLanguage,
  resolveCompozyCodeThemeName,
  type CodeBlockResolvedTheme,
  type CodeBlockThemeMode,
  type CompozyCodeLanguage,
  type CompozyCodeThemeName,
} from "../lib/code-theme";
export {
  AGENT_SLOT_COUNT,
  colorsFor,
  HUMAN_SLOT_COUNT,
  seed,
  SYSTEM_SLOT_COUNT,
  type OwnerColors,
  type OwnerKind,
} from "../lib/owner-palette";
export {
  ComponentBlock,
  type ComponentBlockProps,
} from "../components/custom/component-block/component-block";
export { ComponentBlockBoundary } from "../components/custom/component-block/component-block-boundary";
export {
  ComponentBlockLimitNotice,
  ComponentBlockNotice,
  ComponentBlockLoading,
  type ComponentBlockNoticeProps,
  type ComponentBlockLoadingProps,
} from "../components/custom/component-block/component-block-states";
export type {
  ActionKind as ComponentBlockActionKind,
  BlockAction as ComponentBlockAction,
  BlockActionContext as ComponentBlockActionContext,
  BlockNode as ComponentBlockNode,
  BlockTone as ComponentBlockTone,
  ChoiceOption as ComponentBlockChoiceOption,
  ComponentActionFeedback,
  ComponentBlockActionProps,
  ComponentBlockErrorCode,
  ComponentLiveState,
  ComponentProvenance,
  TranscriptBlock,
} from "../components/custom/component-block/types";
export {
  OpenUIFence,
  type OpenUIFenceProps,
} from "../components/custom/component-block/openui-fence";
export { scanOpenUIFences } from "../components/custom/component-block/openui/fences";
export type {
  OpenUIActionScopeProps,
  OpenUIBlockView,
  OpenUIComponentDescriptor,
  OpenUIComponentStatus,
  OpenUIFenceHost,
  OpenUILibrary,
  OpenUILibrarySchema,
  OpenUIProvenanceResolver,
  OpenUIResolveExtensionNode,
  OpenUIResolveRequest,
  OpenUIResolveResult,
  OpenUISnapshot,
} from "../components/custom/component-block/openui/types";
