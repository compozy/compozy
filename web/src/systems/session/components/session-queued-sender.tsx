import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { Folder } from "@compozy/ui/icons";

import { cn } from "@/lib/utils";
import { Button, Skeleton } from "@compozy/ui";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import { ComputerTag } from "@/systems/computers";

import {
  peerComputerName,
  sessionPartyMark,
  sessionPartyNoReply,
} from "./session-messages/session-message-party";
import type { SessionLabel } from "./session-messages/use-session-label";
import { useSessionMessageOpen } from "./session-messages/use-session-message-open";
import { SubagentAvatar } from "./subagents/subagent-avatar";

/** "From {title}" with the sender's provider mark and its other workspace or computer (Gap 5). */
export function SessionQueuedSender({ party, title }: { party: SessionLabel; title: string }) {
  const locale = useLocale();

  const open = useSessionMessageOpen();
  const computerName = party.computer ? peerComputerName(party.computer, locale) : null;
  const from = m.transcript_messages_from_value({ value: title }, { locale });
  const tooltip =
    sessionPartyNoReply(party, locale) ??
    (computerName === null
      ? from
      : m.transcript_messages_phrase_on_computer(
          { phrase: from, computer: computerName },
          { locale }
        ));
  return (
    <span
      data-testid="composer-queued-sender"
      aria-busy={party.pending || undefined}
      title={party.pending ? undefined : tooltip}
      className="inline-flex max-w-full @lg/queue:max-w-2/5 min-w-0 items-center gap-1.5 text-micro text-muted-foreground"
    >
      {party.alwaysOn ? (
        <AgentMark
          aria-hidden="true"
          appearance={party.alwaysOn.appearance}
          label={party.alwaysOn.label}
          quietIdle
          size={18}
          state="unknown"
        />
      ) : (
        <SubagentAvatar provider={sessionPartyMark(party)} size="sm" className="size-4.5" />
      )}
      <span className="shrink-0">{m.transcript_messages_from({}, { locale })}</span>
      {party.pending ? (
        <Skeleton aria-hidden="true" className="inline-block h-3 w-16 rounded-xs" />
      ) : party.title && party.ownerResolved && open ? (
        <Button
          size="xs"
          variant="link"
          type="button"
          className="h-auto min-w-0 shrink justify-start px-0 text-micro text-fg-2"
          aria-label={m.transcript_messages_open_title({ title }, { locale })}
          onClick={event => open(party, { newWindow: event.metaKey || event.ctrlKey })}
        >
          <span className="truncate">{title}</span>
        </Button>
      ) : (
        <span
          className={cn(
            "min-w-0 truncate",
            party.title === null ? "font-medium text-muted-foreground" : "font-medium text-fg-2"
          )}
        >
          {title}
        </span>
      )}
      {party.computer && computerName !== null ? (
        <span className="inline-flex min-w-0" data-testid="composer-queued-sender-computer">
          <ComputerTag
            iconKind={party.computer.iconKind}
            name={computerName}
            platform={party.computer.platform}
          />
        </span>
      ) : party.workspaceName ? (
        <span
          className="inline-flex min-w-0 items-center gap-0.5 text-subtle"
          data-testid="composer-queued-sender-workspace"
        >
          <Folder aria-hidden="true" className="size-2.75 shrink-0 text-faint" />
          <span className="truncate">{party.workspaceName}</span>
        </span>
      ) : null}
    </span>
  );
}
