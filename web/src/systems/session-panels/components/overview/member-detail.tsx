import { Button, Eyebrow } from "@compozy/ui";
import { ArrowUpRight } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { PanelMemberAvatar } from "@/systems/session-panels/components/blocks/panel-member-avatar";
import { MemberSessionState } from "@/systems/session-panels/components/blocks/panel-session-row";
import type { PanelSessionFacts } from "@/systems/session-panels/lib/panel-bound-session";
import type { PanelBlock } from "@/systems/session-panels/types";

interface MemberDetailProps {
  title: string;
  subtitle?: string;
  updates: ReactNode;
  evidence?: readonly PanelBlock[];
  current?: {
    facts: PanelSessionFacts;
    onOpenFull?: () => void;
    actions: ReactNode;
    activity: ReactNode;
  };
}

function MemberRuntime({
  facts,
  evidence,
  onOpenFull,
}: {
  facts: PanelSessionFacts;
  evidence?: readonly PanelBlock[];
  onOpenFull?: () => void;
}) {
  // The roster reports the worktree branch. Keep the session branch if it differs.
  const repeated = evidence?.some(
    block =>
      block.type === "text" &&
      block.spans?.some(span => span.type === "code" && span.text === facts.branch)
  );
  const branch = repeated ? "" : facts.branch;
  if (!facts.runtime && !branch && !onOpenFull) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-meta text-muted-foreground">
      {facts.runtime ? <span className="min-w-0 truncate">{facts.runtime}</span> : null}
      {branch ? (
        <span className="min-w-0 truncate font-mono text-mono-id" title={branch}>
          {branch}
        </span>
      ) : null}
      {onOpenFull ? (
        <Button variant="quiet" size="xs" type="button" className="ms-auto" onClick={onOpenFull}>
          Open full session <ArrowUpRight aria-hidden="true" />
        </Button>
      ) : null}
    </div>
  );
}

export function MemberDetail({ title, subtitle, updates, evidence, current }: MemberDetailProps) {
  return (
    <>
      <div className="flex min-w-0 flex-col gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <PanelMemberAvatar name={title} size={36} />
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <h2 className="m-0 truncate text-body font-semibold text-fg-strong" title={title}>
              {title}
            </h2>
            {current ? (
              <MemberSessionState facts={current.facts} />
            ) : (
              <span className="text-meta text-muted-foreground">Swarm history</span>
            )}
          </div>
          {current?.actions}
        </div>
        {subtitle ? (
          <p className="m-0 text-small-body text-fg [overflow-wrap:anywhere]">{subtitle}</p>
        ) : null}
        {current ? (
          <MemberRuntime
            facts={current.facts}
            evidence={evidence}
            onOpenFull={current.onOpenFull}
          />
        ) : null}
      </div>
      {current?.activity}
      {updates ? (
        <div className="flex min-w-0 flex-col gap-3 border-t border-line-soft pt-4">
          <Eyebrow>Swarm updates</Eyebrow>
          {updates}
        </div>
      ) : null}
    </>
  );
}
