import type { ReactNode } from "react";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import type { PanelNode } from "../../types";

export function ActivityMember({ member, children }: { member?: PanelNode; children?: ReactNode }) {
  const { inspectMember, memberSessionId } = usePanelBlockHost();
  const session = member?.session_id;
  if (!member || !session || !inspectMember || memberSessionId?.(member.id) !== session)
    return children ?? null;
  return (
    <button
      aria-label={`Inspect ${member.title}`}
      className="inline-flex min-w-0 items-center gap-1.5 rounded-xs text-start outline-none hover:text-brand-strong hover:underline focus-visible:shadow-focus-ring"
      onClick={event => inspectMember(session, event.currentTarget)}
      title={member.title}
      type="button"
    >
      {children ?? <span className="truncate text-brand-strong">Inspect {member.title}</span>}
    </button>
  );
}
