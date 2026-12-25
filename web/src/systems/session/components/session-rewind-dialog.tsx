import type { SessionRewindResult } from "../adapters/session-rewind-api";
import type { SessionRewindTarget } from "../contexts/session-rewind-context-value";
import {
  useSessionRewindDialogController,
  type UnresolvedRewindAttempt,
} from "../hooks/use-session-rewind-dialog-controller";
import { SessionRewindDialogView } from "./session-rewind-dialog-view";

export type { UnresolvedRewindAttempt };

export interface SessionRewindDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  sessionId: string;
  profileName?: string;
  target: SessionRewindTarget;
  /** Session-owned unresolved attempt persisted across dialog close/reopen (`CR-005`). */
  unresolvedAttempt?: UnresolvedRewindAttempt | null;
  onUnresolvedAttemptChange?: (attempt: UnresolvedRewindAttempt | null) => void;
  /** Present when opened from `/rewind` picker; renders Back to Checkpoints. */
  onBack?: () => void;
  /** Optional callback invoked after a committed rewind succeeds. */
  onRewound?: (result: SessionRewindResult) => void;
}

/**
 * Stateful container for `SessionRewindDialogView` (`_uiux.md` S2).
 * Locks the displayed preview tuple into one immutable submit attempt and
 * releases it only on the explicit authoritative refusal allowlist.
 */
export function SessionRewindDialog(props: SessionRewindDialogProps) {
  const viewProps = useSessionRewindDialogController(props);
  return <SessionRewindDialogView {...viewProps} />;
}
