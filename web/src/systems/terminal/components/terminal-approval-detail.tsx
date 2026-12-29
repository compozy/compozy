import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Folder, SquareTerminal, TriangleAlert } from "@compozy/ui/icons";

import { CodeBlock, cn, MonoId } from "@compozy/ui";

import type { TerminalPermissionDetail } from "../lib/terminal-permission";
import { ApprovalParameters } from "./approval-parameters";

export interface TerminalApprovalDetailProps {
  detail: TerminalPermissionDetail;
  hasGateReason?: boolean;
}

/**
 * What the session's decision surface cannot say on its own.
 *
 * The decision itself stays where every tool decision lives — this only adds the
 * terminal facts that surface has no way to infer. What runs is what you read:
 * no summary, no paraphrase, no client-side risk guess.
 */
export function TerminalApprovalDetail({
  detail,
  hasGateReason = false,
}: TerminalApprovalDetailProps) {
  if (detail.kind === "open") {
    return <TerminalOpenApprovalDetail detail={detail} />;
  }
  return <TerminalExecApprovalDetail detail={detail} hasGateReason={hasGateReason} />;
}

function TerminalOpenApprovalDetail({
  detail,
}: {
  detail: Extract<TerminalPermissionDetail, { kind: "open" }>;
}) {
  const locale = useLocale();

  return (
    <div className="flex items-start gap-2" data-testid="terminal-open-approval-detail">
      <SquareTerminal aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-warning" />
      <div className="flex min-w-0 flex-col gap-1.5">
        {detail.title ? (
          <span className="text-form-input wrap-anywhere text-fg">
            {m.terminal_open({}, { locale })} {detail.title}
          </span>
        ) : null}
        {detail.cwd || detail.shell ? (
          <span className="flex min-w-0 flex-wrap items-center gap-1.25 wrap-anywhere font-mono text-eyebrow text-subtle">
            {detail.cwd ? (
              <>
                <Folder aria-hidden="true" className="size-3" />
                {detail.cwd}
              </>
            ) : null}
            {detail.shell ? <span>{detail.cwd ? `· ${detail.shell}` : detail.shell}</span> : null}
          </span>
        ) : null}
        <ApprovalParameters parameters={detail.parameters} />
      </div>
    </div>
  );
}

function TerminalExecApprovalDetail({
  detail,
  hasGateReason,
}: {
  detail: Extract<TerminalPermissionDetail, { kind: "exec" }>;
  hasGateReason: boolean;
}) {
  const locale = useLocale();

  const danger = detail.risk === "irreversible";
  return (
    <div className="flex min-w-0 flex-col gap-2" data-testid="terminal-approval-detail">
      {danger ? (
        <span
          className="flex items-center gap-1.5 font-semibold text-destructive text-transcript-meta"
          data-testid="terminal-approval-irreversible"
        >
          <TriangleAlert aria-hidden="true" className="size-3 shrink-0" />
          {m.terminal_this_cant_be_undone({}, { locale })}
        </span>
      ) : null}
      <CodeBlock
        caption=""
        className={cn(danger && "border-transparent bg-destructive-tint shadow-destructive-inset")}
        code={detail.command}
        copyLabel={m.terminal_copy_command({}, { locale })}
        data-testid="terminal-approval-command"
        density="compact"
        language="bash"
        showPrompt
        wrapLines
      />
      {detail.cwd || detail.terminalId ? (
        <span className="flex min-w-0 flex-wrap items-center gap-1.25 wrap-anywhere font-mono text-eyebrow text-subtle">
          {detail.cwd ? (
            <>
              <Folder aria-hidden="true" className="size-3" />
              {detail.cwd}
            </>
          ) : null}
          {detail.terminalId ? (
            <MonoId
              className={detail.cwd ? "ml-1.5" : undefined}
              size="sm"
              value={detail.terminalId}
            />
          ) : null}
        </span>
      ) : null}
      <ApprovalParameters parameters={detail.parameters} />
      {detail.risk === "unclassifiable" && !hasGateReason ? (
        <p className="text-eyebrow text-faint" data-testid="terminal-approval-unclassifiable">
          {m.terminal_couldnt_be_classified_so_it_always_asks({}, { locale })}
        </p>
      ) : null}
    </div>
  );
}
