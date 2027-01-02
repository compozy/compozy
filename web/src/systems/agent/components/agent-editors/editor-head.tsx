/** The head every editor shares: the agent, large and in its current pose, and what this page is. */
import type { AgentAvatarState } from "@compozy/ui";
import { HelpTip } from "@compozy/ui";
import type { ReactNode } from "react";

import { agentEditorMark } from "../../lib/agent-editor-mark";
import type { AgentPayload } from "../../types";
import { AgentMark } from "../agent-mark";

export function EditorHead({
  agent,
  title,
  subtitle,
  help,
  state = "idle",
  children,
}: {
  agent: AgentPayload;
  title: string;
  subtitle: ReactNode;
  /** What the title means, for a term that the page introduces. */
  help?: { label: string; text: string };
  state?: AgentAvatarState;
  children?: ReactNode;
}) {
  return (
    <header className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
      <AgentMark
        {...agentEditorMark(agent)}
        provider={agent.provider}
        quietIdle
        size={56}
        state={state}
      />
      <div className="flex min-w-0 flex-1 basis-36 flex-col gap-0.5">
        <div className="flex min-w-0 items-center gap-1.5">
          <h2 className="text-ui-title-lg font-medium text-fg">{title}</h2>
          {help ? <HelpTip label={help.label}>{help.text}</HelpTip> : null}
        </div>
        <p className="text-pretty wrap-anywhere text-body text-muted-foreground">{subtitle}</p>
      </div>
      {children}
    </header>
  );
}
