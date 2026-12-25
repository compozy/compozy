import { Fragment, useId, type ReactNode } from "react";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_chat";
import { FolderLock, ShieldCheck } from "@compozy/ui/icons";
import { isInternalRead } from "./session-timeline-summary";
import { cn, TranscriptDisclosure } from "@compozy/ui";

import {
  ComponentBlockRow,
  PermissionDataPart,
  SessionToolCallRow,
  ThinkingBlock,
} from "@/systems/session";
import { DisclosureOwner } from "@/systems/session/contexts/transcript-disclosures-provider";
import { useDisclosureChoice } from "@/systems/session/hooks/use-disclosure-choice";
import {
  useOptionalSessionNavigationTarget,
  useRevealHold,
} from "./hooks/session-navigation-target-context";
import { isAutomaticApproval, isCompozyPermissionData } from "./session-timeline-permissions";
import { toolComponentOf } from "./session-timeline-components";
import { toolMessageFromPart } from "./session-timeline-tool-message";
import {
  isStreamingState,
  isInterruptedState,
  type SessionTimelineDataPart,
  type SessionWorkApprovals,
  type SessionWorkComponents,
  type SessionWorkEntry,
  type SessionWorkRow,
} from "./session-timeline.logic";

export function SessionWorkApprovalReceipt({
  part,
  paired,
}: {
  part: SessionTimelineDataPart;
  paired?: boolean;
}) {
  if (!isCompozyPermissionData(part.data)) return null;
  return (
    <div data-part-index={part.partIndex} className="min-w-0">
      <PermissionDataPart data={part.data} paired={paired} />
    </div>
  );
}

/**
 * A card, skeleton, or failure notice directly under its tool row (S1), visible
 * without opening the row. A notice sits closer to the row than a card.
 */
function SessionWorkComponent({ part }: { part: SessionTimelineDataPart }) {
  const component = toolComponentOf(part);
  if (!component) return null;
  const notice = component.status !== "pending" && component.block === null;
  return (
    <div
      className={cn("min-w-0 pl-transcript-detail-indent", notice ? null : "mt-0.5")}
      data-part-index={part.partIndex}
      data-slot="transcript-attached-block"
    >
      <ComponentBlockRow part={component} />
    </div>
  );
}

/** Render the original part; grouping never replaces its detail or copy actions. */
export function SessionWorkEntryView({
  entry,
  approvals,
  components,
  active,
  turnFailed,
  disclosed = false,
  onRail = false,
}: {
  entry: SessionWorkEntry;
  /** Receipts of the row's calls; this entry draws its own under the tool. */
  approvals?: SessionWorkApprovals;
  /** Cards of the row's calls; this entry draws its own under the tool. */
  components?: SessionWorkComponents;
  active: boolean;
  turnFailed: boolean;
  disclosed?: boolean;
  /** The entry hangs off a work group's rail: the branch is its bullet. */
  onRail?: boolean;
}) {
  const navigation = useOptionalSessionNavigationTarget();
  const id = entry.kind === "tool" ? `tool:${entry.toolCallId}` : `${entry.kind}:${entry.id}`;
  const hold = useRevealHold(
    id,
    reveal =>
      reveal.partIndex !== null &&
      ((entry.partIndex === reveal.partIndex && (entry.kind === "reasoning" || reveal.opensBody)) ||
        (entry.kind === "tool" &&
          !!approvals
            ?.get(entry.toolCallId)
            ?.some(part => part.partIndex === reveal.partIndex && isAutomaticApproval(part))))
  );
  if (entry.kind === "data") return <SessionWorkApprovalReceipt part={entry} />;
  if (entry.kind === "reasoning") {
    return (
      <DisclosureOwner id={id}>
        <ThinkingBlock
          thinking={entry.text}
          defaultOpen={disclosed}
          thinkingComplete={!isStreamingState(entry.state)}
          partIndex={entry.partIndex}
          revealOpen={hold.held}
          onRevealRelease={hold.release}
        />
      </DisclosureOwner>
    );
  }
  const automatic: SessionTimelineDataPart[] = [];
  const manual: SessionTimelineDataPart[] = [];
  for (const part of approvals?.get(entry.toolCallId) ?? []) {
    if (isAutomaticApproval(part)) automatic.push(part);
    else manual.push(part);
  }
  return (
    <DisclosureOwner id={id}>
      <SessionToolCallRow
        permissions={automatic}
        message={toolMessageFromPart(entry)}
        partIndex={entry.partIndex}
        turnSettled={!active}
        interrupted={entry.status === "interrupted" || isInterruptedState(entry.state)}
        turnFailed={turnFailed}
        onRail={onRail}
        revealOpen={hold.held}
        onRevealRelease={hold.release}
        {...(hold.held && navigation?.reveal?.field
          ? { revealField: navigation.reveal.field }
          : {})}
      />
      {manual.map(part => (
        <SessionWorkApprovalReceipt key={part.id} part={part} paired />
      ))}
      {components?.get(entry.toolCallId)?.map(part => (
        <SessionWorkComponent key={part.id} part={part} />
      ))}
    </DisclosureOwner>
  );
}

const railStep = "session-rail-step min-w-0 before:left-[13px]! after:left-[13px]!";

function WorkDisclosure({
  name,
  parts,
  audit,
  label,
  children,
}: {
  /** Tells this disclosure from the others of its message. */
  name: string;
  parts: readonly SessionWorkEntry[] | readonly SessionTimelineDataPart[];
  audit: boolean;
  label: string;
  children: ReactNode;
}) {
  const [ownOpen, setOpen] = useDisclosureChoice(name);
  const id = useId();
  const hold = useRevealHold(
    id,
    reveal => reveal.partIndex !== null && parts.some(part => part.partIndex === reveal.partIndex)
  );
  const open = ownOpen === true || hold.held;
  return (
    <div data-testid={audit ? "turn-permissions-audit" : "internal-reads-disclosure"}>
      <TranscriptDisclosure
        expanded={open}
        onToggle={() => {
          if (hold.held) hold.release();
          setOpen(!open);
        }}
        aria-controls={open ? id : undefined}
        className="min-h-6 py-0.5 text-transcript-meta text-subtle"
        label={label}
        icon={
          audit ? (
            <ShieldCheck aria-hidden="true" className="size-3.5 text-success" />
          ) : (
            <FolderLock aria-hidden="true" className="size-3.5 text-subtle" />
          )
        }
      />
      {open ? (
        <div id={id} className="session-rail flex min-w-0 flex-col">
          {children}
        </div>
      ) : null}
    </div>
  );
}

export function SessionWorkEntries({
  row,
  turnFailed,
  onRail = false,
}: {
  row: SessionWorkRow;
  turnFailed: boolean;
  onRail?: boolean;
}) {
  const locale = useLocale();
  const internal = row.entries.filter(entry => entry.kind === "tool" && isInternalRead(entry));
  const audit = row.audit ?? [];
  const renderEntry = (entry: SessionWorkEntry, branch: boolean) => {
    const content = (
      <SessionWorkEntryView
        entry={entry}
        approvals={row.approvals}
        components={row.components}
        disclosed={branch}
        onRail={branch}
        active={row.active}
        turnFailed={turnFailed}
      />
    );
    const key = entry.kind + ":" + entry.id;
    return branch ? (
      <div key={key} className={railStep}>
        {content}
      </div>
    ) : (
      <Fragment key={key}>{content}</Fragment>
    );
  };
  return (
    <>
      {row.entries.map(entry =>
        entry.kind === "tool" && isInternalRead(entry) ? null : renderEntry(entry, onRail)
      )}
      {internal.length ? (
        <div className={onRail ? railStep : undefined}>
          <WorkDisclosure
            name={`${row.id}:internal`}
            parts={internal}
            audit={false}
            label={(internal.length === 1
              ? m.web_chat_internal_reads_one
              : m.web_chat_internal_reads_many)(
              { count: internal.length.toLocaleString(locale) },
              { locale }
            )}
          >
            {internal.map(entry => renderEntry(entry, true))}
          </WorkDisclosure>
        </div>
      ) : null}
      {audit.length ? (
        <div className={onRail ? railStep : undefined}>
          <WorkDisclosure
            name={`${row.id}:audit`}
            parts={audit}
            audit
            label={m.web_chat_turn_permissions_audit(
              { count: audit.length.toLocaleString(locale) },
              { locale }
            )}
          >
            {audit.map(part => (
              <div key={part.id} className={railStep}>
                <SessionWorkApprovalReceipt part={part} />
              </div>
            ))}
          </WorkDisclosure>
        </div>
      ) : null}
    </>
  );
}
