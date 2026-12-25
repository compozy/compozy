import { useLocale } from "@compozy/i18n/react";
import { Time } from "@compozy/ui";

import { cn } from "@/lib/utils";
import {
  useSessionDisplayTitle,
  SessionBadgeGlyph,
  sessionBadgeSignal,
  sessionBadgeWordClass,
  sessionWaitingOn,
  type SessionPayload,
} from "@/systems/session";

import { attentionOrderKey } from "../lib/attention-order";
import { OsPaletteRowMark } from "./os-palette-row-mark";
import { ProfileOwnerTag, type ProfileOwner } from "@/systems/profiles";
import { AgentIdentityChip } from "@/systems/agent/components/agent-identity-mark";

export interface OsPaletteSessionRowProps {
  /**
   * The session's profile, supplied only under the aggregate lens — the
   * palette speaks the same owner vocabulary as the listing rows.
   */
  owner?: ProfileOwner;
  session: SessionPayload;
  /** The workspace name, shown only once the list reaches past this workspace. */
  workspaceLabel?: string;
}

/**
 * One session inside the palette Sessions view: the 18 px roundel, the title,
 * the plain state word beside its agent, and how long ago that state changed.
 *
 * The state is always spelled out in plain words (`displayLabel`), so the
 * roundel's tone is never the only thing carrying it; the exact state token
 * stays one step deeper in `data-session-state`.
 */
export function OsPaletteSessionRow({ session, owner, workspaceLabel }: OsPaletteSessionRowProps) {
  const locale = useLocale();

  const waitingOn = sessionWaitingOn(session);
  const signal = sessionBadgeSignal(session.badge, waitingOn, locale);
  const agentName = session.agent_name?.trim() ?? "";
  const title = useSessionDisplayTitle(session);
  return (
    <>
      <OsPaletteRowMark>
        <SessionBadgeGlyph badge={session.badge} waitingOn={waitingOn} />
      </OsPaletteRowMark>
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="truncate text-small-body leading-tight font-medium text-fg-strong">
          {title}
        </span>
        <span className="flex min-w-0 items-center gap-1.5 text-eyebrow leading-snug text-subtle">
          <span
            className={cn("shrink-0", sessionBadgeWordClass(session.badge, waitingOn, locale))}
            data-session-state={signal.label}
          >
            {signal.displayLabel}
          </span>
          {agentName === "" ? null : (
            <AgentIdentityChip
              agentScope={{ workspace: session.workspace_id }}
              name={agentName}
              size={14}
            />
          )}
          {workspaceLabel === undefined ? null : (
            <span className="min-w-0 truncate font-mono text-eyebrow text-subtle">
              {workspaceLabel}
            </span>
          )}
        </span>
      </span>
      {owner ? <ProfileOwnerTag compact className="ms-auto shrink-0" owner={owner} /> : null}
      <Time
        iso={attentionOrderKey(session)}
        className={cn("shrink-0 font-mono text-eyebrow text-subtle", owner ? "" : "ms-auto")}
      />
    </>
  );
}
