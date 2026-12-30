/**
 * Pure reads over transcript message parts: payload guards, tool results, and the state of a
 * tool row.
 */
import { isRecord } from "../internal/records";
import type {
  AgentEventPayload,
  SessionCompactionItemData,
  SessionReportData,
  ToolArtifactRef,
  ToolUseResult,
} from "./event-payloads";
import type { ToolCardDetails } from "./tool-details";
import { isToolImageText, toolImageRefs } from "./tool-images";

export function isAgentEventPayload(value: unknown): value is AgentEventPayload {
  return isRecord(value) && typeof value.type === "string";
}

/**
 * True when a message's parts carry a compaction item — the message the transcript
 * projects per compaction id. The thread runtime normalizes `data-compozy-compaction`
 * parts to `{ type: "data", name: "compozy-compaction" }`; both shapes count.
 */
export function messageHasCompactionPart(content: unknown): boolean {
  return (
    Array.isArray(content) &&
    content.some(
      part =>
        isRecord(part) &&
        (part.type === "data-compozy-compaction" ||
          (part.type === "data" && part.name === "compozy-compaction"))
    )
  );
}

/** True when a message carries an always-on agent's report. */
export function messageHasReportPart(content: unknown): boolean {
  return (
    Array.isArray(content) &&
    content.some(
      part =>
        isRecord(part) &&
        (part.type === "data-compozy-report" ||
          (part.type === "data" && part.name === "compozy-report"))
    )
  );
}

function isOptionalString(value: unknown): boolean {
  return value === undefined || typeof value === "string";
}

/** A `data-compozy-compaction` payload: one observed agent compaction (any `status` string). */
export function isCompactionItemData(value: unknown): value is SessionCompactionItemData {
  return (
    isRecord(value) &&
    value.kind === "compaction" &&
    typeof value.compaction_id === "string" &&
    typeof value.status === "string" &&
    typeof value.started_at === "string" &&
    isOptionalString(value.summary) &&
    isOptionalString(value.error) &&
    isOptionalString(value.ended_at)
  );
}

export function isSessionReportData(value: unknown): value is SessionReportData {
  return (
    isRecord(value) &&
    typeof value.report_id === "string" &&
    typeof value.instance_id === "string" &&
    typeof value.kind === "string" &&
    typeof value.created_at === "string"
  );
}

/** The verdicts of a delivery check that ask the operator to look. */
export type DeliveryCheckAlert = "needs_you" | "blocked";

/**
 * True for the daemon's check of a finished turn (`internal/daemon/boot_delivery_checks.go`). It
 * shares the `activity` kind with a check-in that changed something, so the reason tells them apart.
 */
export function isDeliveryCheckPayload(payload: unknown): boolean {
  return isRecord(payload) && payload.reason === "delivery_check";
}

/** Null for every other verdict: the reply already in the conversation says enough. */
export function deliveryCheckAlert(payload: unknown): DeliveryCheckAlert | null {
  if (!isRecord(payload) || !isDeliveryCheckPayload(payload)) return null;
  const state = payload.delivery_state;
  return state === "needs_you" || state === "blocked" ? state : null;
}

/** True for a delivery check that a conversation does not show. */
export function isSilentDeliveryCheck(payload: unknown): boolean {
  return isDeliveryCheckPayload(payload) && deliveryCheckAlert(payload) === null;
}

function artifactRefFromValue(value: unknown): ToolArtifactRef | null {
  if (!isRecord(value) || typeof value.uri !== "string") return null;
  return {
    uri: value.uri,
    name: typeof value.name === "string" ? value.name : undefined,
    mime_type: typeof value.mime_type === "string" ? value.mime_type : undefined,
    bytes: typeof value.bytes === "number" ? value.bytes : undefined,
    sha256: typeof value.sha256 === "string" ? value.sha256 : undefined,
  };
}

function artifactRefsFromValue(value: unknown): ToolArtifactRef[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const artifacts = value.flatMap(candidate => {
    const artifact = artifactRefFromValue(candidate);
    return artifact ? [artifact] : [];
  });
  return artifacts.length > 0 ? artifacts : undefined;
}

function firstTextContent(value: unknown): string | undefined {
  if (!Array.isArray(value)) return undefined;
  for (const candidate of value) {
    if (!isRecord(candidate)) continue;
    if (typeof candidate.text === "string") return candidate.text;
    if (isRecord(candidate.content) && typeof candidate.content.text === "string") {
      return candidate.content.text;
    }
  }
  return undefined;
}

interface ToolResultEnvelope {
  preview?: string;
  truncated?: boolean;
  artifacts?: ToolArtifactRef[];
}

function envelopeFromRecord(value: Record<string, unknown>): ToolResultEnvelope | null {
  const artifacts = artifactRefsFromValue(value.artifacts);
  const preview =
    typeof value.preview === "string" ? value.preview : firstTextContent(value.content);
  const truncated = value.truncated === true || artifacts !== undefined;
  if (preview === undefined && !truncated && artifacts === undefined) return null;
  return { preview, truncated, artifacts };
}

function envelopeFromMetadata(value: Record<string, unknown>): ToolResultEnvelope | null {
  const metadata = isRecord(value._meta) ? value._meta : undefined;
  const artifacts = artifactRefsFromValue(metadata?.["compozy/artifacts"]);
  if (!artifacts) return null;
  return {
    preview: firstTextContent(value.content),
    truncated: true,
    artifacts,
  };
}

function envelopeAtLevel(value: Record<string, unknown>): ToolResultEnvelope | null {
  return envelopeFromRecord(value) ?? envelopeFromMetadata(value);
}

/** Preserve the frozen oversized-result fields across direct ToolResult and ACP/MCP wrappers. */
function toolResultEnvelope(value: Record<string, unknown>): ToolResultEnvelope {
  const direct = envelopeAtLevel(value);
  if (direct) return direct;

  for (const candidate of [value.rawOutput, value.raw_output]) {
    if (!isRecord(candidate)) continue;
    const nested = envelopeAtLevel(candidate);
    if (nested) return nested;
  }
  return {};
}

/**
 * Normalize a raw tool result payload into a `ToolUseResult`. Consolidates the
 * shape handling both render paths need (assistant-ui toolkit + derive layer):
 * CompozyOS event payloads fold through `parseToolUseResult`, strings become `content`,
 * and any other record is preserved as `rawOutput`. Absent output stays absent.
 */
export function resolveToolResult(
  result: unknown,
  details?: ToolCardDetails
): ToolUseResult | undefined {
  if (details) return { images: details.images, error: details.error };
  if (result === undefined || result === null) return undefined;
  if (isAgentEventPayload(result)) return parseToolUseResult(result);
  if (typeof result === "string") return { content: result };
  if (isRecord(result)) {
    return {
      stdout: typeof result.stdout === "string" ? result.stdout : undefined,
      stderr: typeof result.stderr === "string" ? result.stderr : undefined,
      filePath:
        typeof result.filePath === "string"
          ? result.filePath
          : typeof result.file_path === "string"
            ? result.file_path
            : undefined,
      content: typeof result.content === "string" ? result.content : undefined,
      structuredPatch: Array.isArray(result.structuredPatch)
        ? result.structuredPatch
        : Array.isArray(result.structured_patch)
          ? result.structured_patch
          : undefined,
      error: typeof result.error === "string" ? result.error : undefined,
      rawOutput: result,
      ...toolResultEnvelope(result),
    };
  }
  return { content: String(result) };
}

function nonEmptyString(value: unknown): boolean {
  return typeof value === "string" && value.trim().length > 0;
}

/** A tool call carries meaningful input once its args object has at least one key. */
export function hasToolInput(input: Record<string, unknown> | undefined): boolean {
  return input !== undefined && Object.keys(input).length > 0;
}

/** The tool result payload reports its own error field (error-shaped output). */
function toolResultHasError(result: ToolUseResult): boolean {
  return nonEmptyString(result.error);
}

/**
 * True when a resolved tool produced no substantive output. Only explicit output
 * channels count; `rawOutput` alone (a catch-all echo of the raw payload) does not
 * promote an otherwise-empty result to `success`. An empty result is neutral and
 * stays `empty` (Minus) until the turn settles.
 */
export function toolResultIsEmpty(result: ToolUseResult | undefined): boolean {
  if (!result) return true;
  if (result.truncated === true) return false;
  if (nonEmptyString(result.preview)) return false;
  if (Array.isArray(result.artifacts) && result.artifacts.length > 0) return false;
  if (result.images && result.images.length > 0) return false;
  if (nonEmptyString(result.error)) return false;
  if (nonEmptyString(result.content)) return false;
  if (nonEmptyString(result.stdout)) return false;
  if (nonEmptyString(result.stderr)) return false;
  if (nonEmptyString(result.filePath)) return false;
  if (Array.isArray(result.structuredPatch) && result.structuredPatch.length > 0) return false;
  return true;
}

// Last-resort failure flag: some providers report a clean lifecycle while the
// failure text lands on the error channel. Scoped to `stderr` + exit-code shapes
// only — never file `content` or `stdout` — to avoid the locale/substring false
// positives called out in analysis/02 §5. Explicit `toolError` / `result.error`
// are always preferred over this heuristic.
const STDERR_FAILURE_PATTERNS: readonly RegExp[] = [
  /command not found/i,
  /no such file or directory/i,
  /\bENOENT\b/,
  /exit(?:ed)? with (?:exit )?code\s+[1-9]\d*/i,
  /exit status\s+[1-9]\d*/i,
];

function toolOutputLooksLikeFailure(result: ToolUseResult): boolean {
  if (!nonEmptyString(result.stderr)) return false;
  const stderr = result.stderr as string;
  return STDERR_FAILURE_PATTERNS.some(pattern => pattern.test(stderr));
}

export interface ToolRowStatusInput {
  details?: ToolCardDetails;
  /** Explicit CompozyOS runtime error (assistant-ui `output-error`). */
  toolError?: boolean;
  /** Normalized tool output; absent while the call is in flight or ended without a result. */
  toolResult?: ToolUseResult;
  /** A terminal receipt can acknowledge a tool without an output body. */
  resultReceived?: boolean;
  /** Whether the call already carries input args. */
  hasInput: boolean;
  /** True once the owning turn has settled — promotes neutral rows to success. */
  turnSettled: boolean;
}

/** The states the transcript alone can prove. A view adds its own (declined, stopped, …). */
export type ToolRowState = "pending" | "running" | "failed" | "success" | "empty";

export interface ToolRowStatus {
  status: ToolRowState;
  /** Only a true runtime error tones the heading danger. */
  runtimeError: boolean;
}

/**
 * Single source of truth for a tool row's state. Prefers explicit CompozyOS signals
 * (`toolError`, then the result's own `error` field) and only falls back to the
 * stderr failure heuristic. A resultless call fails once its turn settles instead
 * of remaining active forever. Neutral (empty-output) rows show `empty` (Minus)
 * while the turn streams and promote to `success` (Check) once it settles — never
 * before, so no premature green appears mid-stream.
 */
export function deriveToolRowStatus(input: ToolRowStatusInput): ToolRowStatus {
  const { toolError, toolResult, hasInput, turnSettled } = input;
  if (toolError) {
    return { status: "failed", runtimeError: true };
  }
  if (input.details) {
    const { outcome } = input.details;
    if (outcome === "failed") return { status: "failed", runtimeError: false };
    return {
      status: outcome === "content" || turnSettled ? "success" : "empty",
      runtimeError: false,
    };
  }
  if (toolResult === undefined && input.resultReceived) {
    return { status: turnSettled ? "success" : "empty", runtimeError: false };
  }
  if (toolResult === undefined) {
    if (turnSettled) {
      return { status: "failed", runtimeError: false };
    }
    return { status: hasInput ? "running" : "pending", runtimeError: false };
  }
  if (toolResultHasError(toolResult) || toolOutputLooksLikeFailure(toolResult)) {
    return { status: "failed", runtimeError: false };
  }
  if (!toolResultIsEmpty(toolResult)) {
    return { status: "success", runtimeError: false };
  }
  return { status: turnSettled ? "success" : "empty", runtimeError: false };
}

export function parseToolUseResult(event: AgentEventPayload): ToolUseResult {
  const images = toolImageRefs(event.tool_images);
  if (isRecord(event.raw)) {
    // Without its bytes, a JSON copy of the image blocks tells the reader nothing.
    const outputText = (value: unknown) =>
      typeof value === "string" && !(images && isToolImageText(value)) ? value : undefined;
    return {
      stdout: outputText(event.raw.stdout),
      stderr: typeof event.raw.stderr === "string" ? event.raw.stderr : undefined,
      filePath:
        typeof event.raw.filePath === "string"
          ? event.raw.filePath
          : typeof event.raw.file_path === "string"
            ? event.raw.file_path
            : undefined,
      content: outputText(event.raw.content),
      structuredPatch: Array.isArray(event.raw.structuredPatch)
        ? event.raw.structuredPatch
        : Array.isArray(event.raw.structured_patch)
          ? event.raw.structured_patch
          : undefined,
      error: typeof event.raw.error === "string" ? event.raw.error : event.error,
      images,
      rawOutput: event.raw,
      ...toolResultEnvelope(event.raw),
    };
  }

  return {
    content: event.text,
    error: event.error,
    ...(images ? { images } : {}),
  };
}
