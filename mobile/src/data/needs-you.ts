import type { HeldAction, HeldActionsApi } from "./held-actions";
import type {
  ClarificationAnswerRequest,
  InteractionAnswerResult,
  InteractionRead,
  NeedsYouComputerInput,
  NeedsYouSession,
  PendingInteraction,
  PermissionRequest,
} from "@compozy/client-core";

/** Names one request. Request IDs are unique only inside one computer. */
export interface RequestTarget {
  computerId: string;
  workspaceId: string;
  sessionId: string;
  /**
   * `provider_request_id` of the interaction. A notification carries its `interaction_id`. The
   * computer reads both.
   */
  requestId: string;
}

/** `computer.status` while the first connection to a computer runs, so its requests are unknown. */
export const CONNECTING_COMPUTER_STATUS = "connecting";

/**
 * The pending requests of one computer. Its `computer.status` is `offline` when the
 * phone cannot reach it. The queue then hides its items.
 */
export interface NeedsYouComputer extends NeedsYouComputerInput {
  held?: ReadonlyMap<string, HeldAction>;
  /**
   * The permission requests as the session transcript holds them, by `needsYouItemKey`: two
   * sessions can use the same request ID. They carry the exact command or file change, which
   * the pending interaction does not have (US-018.AC-1).
   */
  permissions?: ReadonlyMap<string, PermissionRequest>;
  /** The last read of an online computer failed, so these requests are the last known ones. */
  stale?: boolean;
}

/** One request read by ID, for a card that opens after the request left the queue. */
export interface RequestRecord {
  held?: HeldAction;
  /** `kind` tells a question from a permission request. */
  read: InteractionRead & { readonly kind: string };
  /** Empty while the phone does not know the name. */
  computerName: string;
  session: NeedsYouSession | null;
  /** `request` of the read. The computer sends it only while the request is pending. */
  interaction: PendingInteraction | null;
  permission: PermissionRequest | null;
}

/** The approve body: the released fields of the mobile operation set. */
export interface PermissionDecisionBody {
  request_id: string;
  turn_id: string;
  decision: string;
}

/** The computer capability selects the answer form. */
export type QuestionAnswerBody = ClarificationAnswerRequest;

/** Pending permission requests and agent questions (US-017 to US-019). Calls reject with `ComputerApiError`. */
export interface NeedsYouApi {
  held?: HeldActionsApi;
  canAnswerSet?(computerId: string): boolean;
  /**
   * Every computer the phone can use, with its pending requests. Request details that the computer
   * did not have yet wait for a later read. `readMissing` reads them now, for a user who refreshes.
   */
  list(options?: { readMissing?: boolean }): Promise<NeedsYouComputer[]>;
  /**
   * Calls `onChange` when a request appears or leaves on any computer. The call comes at most
   * 2 seconds after the change, and the caller then reads the list. So an answer on the desktop
   * leaves the queue within 5 seconds (US-017.EC-1), but a slow network adds its own time.
   * Returns the unsubscribe function.
   */
  watch(onChange: () => void): () => void;
  /** `POST …/sessions/:session_id/approve`. */
  approve(target: RequestTarget, body: PermissionDecisionBody): Promise<InteractionAnswerResult>;
  /** `POST …/sessions/:session_id/clarifications/:request_id/answer`. */
  answer(target: RequestTarget, body: QuestionAnswerBody): Promise<InteractionAnswerResult>;
  /** `GET …/sessions/:session_id/interactions/:request_id`. */
  read(target: RequestTarget): Promise<RequestRecord>;
  /** Names of the account's devices by ID (`GET /v1/devices`), for "Already answered on …". */
  deviceNames(): Promise<ReadonlyMap<string, string>>;
}
