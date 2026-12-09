/**
 * Parts of the moved-copy screen that compose production views with scene data: the earlier
 * conversation and fork divider of the forked session, and the fork dialog over the moved copy.
 */
import { useState } from "react";

import { TranscriptDisclosure } from "@compozy/ui";

import { SessionContinueDivider } from "@/systems/session/components/session-continue-divider";
import {
  SessionForkDialogView,
  type SessionForkCodeSource,
} from "@/systems/session/components/session-fork-dialog-view";
import type { SessionOriginView } from "@/systems/session/lib/session-origin";
import {
  MOVE_FORK_BRANCH,
  MOVE_SESSION_TITLE,
} from "@/systems/session/mocks/session-move-fixtures";

import { AgentTurn, UserTurn } from "../always-on-agents-shared/transcript";
import { HandoffToolRow } from "../session-machine-handoff-shared/handoff-transcript";
import { SOURCE_TURNS_SETTLED } from "../session-machine-handoff-shared/handoff-fixtures";
import { FORK_COMMITTED_CHILD, FORK_PREVIEW } from "./moved-copy-scenes";

/** US-013 AC-3: the fork names its source as a moved session. */
const FORK_ORIGIN: SessionOriginView = {
  kind: "fork",
  parentSessionId: "sess-checkout-flake",
  verb: "Forked from",
  pillSubject: MOVE_SESSION_TITLE,
  dividerSubject: "a moved session",
  linkable: true,
};

/**
 * The conversation the fork inherited, above its divider: one counted line, and the read-only
 * turns on a hairline gutter when opened. The same shape as the production inherited block.
 */
export function ForkEarlierConversation() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <section aria-label="Earlier conversation" className="flex flex-col pt-2">
        <TranscriptDisclosure
          expanded={open}
          icon={null}
          label={`Earlier conversation · ${SOURCE_TURNS_SETTLED.length} messages`}
          onToggle={() => setOpen(value => !value)}
          variant="turn"
        />
        {open ? (
          <div className="mt-2 flex flex-col gap-4 border-s border-line-soft ps-4">
            {SOURCE_TURNS_SETTLED.map(turn =>
              turn.role === "user" ? (
                <UserTurn key={turn.id}>{turn.text}</UserTurn>
              ) : (
                <div className="flex flex-col gap-2" key={turn.id}>
                  {(turn.tools ?? []).map(tool => (
                    <HandoffToolRow key={tool.id} tool={tool} />
                  ))}
                  <AgentTurn>{turn.text}</AgentTurn>
                </div>
              )
            )}
          </div>
        ) : null}
      </section>
      <SessionContinueDivider onOpenSource={() => undefined} origin={FORK_ORIGIN} />
    </>
  );
}

export interface MovedForkDialogProps {
  codeSource: SessionForkCodeSource;
  onClose: () => void;
  onFork: () => void;
}

/** Fork session over the moved copy, with the new branch, the code source and the note. */
export function MovedForkDialog({ codeSource, onClose, onFork }: MovedForkDialogProps) {
  const [open, setOpen] = useState(true);
  return (
    <SessionForkDialogView
      agentName="general"
      canSubmit
      committedChild={FORK_COMMITTED_CHILD}
      fenceConflict={false}
      isSubmitting={false}
      moved={{
        sourceName: "MacBook",
        targetName: "devbox",
        branch: MOVE_FORK_BRANCH,
        codeSource,
      }}
      nativeClone={false}
      onOpenChange={next => {
        setOpen(next);
        if (!next) onClose();
      }}
      onRetryPreview={() => undefined}
      onSubmit={onFork}
      open={open}
      previewRefusal={null}
      previewView={FORK_PREVIEW}
      provider="claude"
      sourceTitle={MOVE_SESSION_TITLE}
      submitError={null}
    />
  );
}
