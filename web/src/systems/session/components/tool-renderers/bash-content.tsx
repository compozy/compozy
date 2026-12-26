import { leadingCdDir } from "@compozy/client-core";
import * as tools from "@compozy/i18n/messages/transcript_tools";
import { CopyIconButton, ToolCallRow } from "@compozy/ui";
import { toolExitCode } from "../../lib/tool-exit-code";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { ChevronsUpDown } from "@compozy/ui/icons";

import { PAYLOAD_PREVIEW_MAX_CHARS } from "../../lib/session-payload-truncation";
import { useDisclosureChoice } from "../../hooks/use-disclosure-choice";
import type { UIMessage } from "../../types";
import { DetailPayload } from "./detail-payload";
import { DetailPre } from "./detail-pre";

const VISIBLE_OUTPUT_LINES = 20;

function clampLines(text: string, expanded: boolean, visibleLines = VISIBLE_OUTPUT_LINES): string {
  if (expanded) return text;
  if (visibleLines <= 0) return "";
  const lines = text.split("\n");
  if (lines.length <= visibleLines) return text;
  return lines.slice(0, visibleLines).join("\n");
}

function lineCount(text: string): number {
  return text.length > 0 ? text.split("\n").length : 0;
}

/** Format non-stderr output (stderr renders separately as danger text lines). */
function formatBashOutput(result: NonNullable<UIMessage["toolResult"]>): string {
  const parts: string[] = [];
  if (result.stdout) parts.push(result.stdout);
  if (result.content && !result.stdout) parts.push(result.content);
  return parts.join("\n");
}

/**
 * Bash detail in the rail grammar: the full command as a context line, stdout
 * as muted mono, stderr and error channels as danger **text** — never a tinted
 * block or ring.
 */
export function BashContent({ message }: { message: UIMessage }) {
  const locale = useLocale();
  const command = message.toolInput?.command;
  const code = toolExitCode(message);
  const cwd =
    message.toolInput?.cwd ??
    message.toolInput?.working_directory ??
    message.toolInput?.Cwd ??
    (typeof command === "string" ? leadingCdDir(command) : null);
  return (
    <div className="min-w-0 overflow-hidden rounded-lg border border-line-soft bg-code-bg">
      <div className="flex items-center gap-2 border-b border-line-soft bg-surface-2 px-2.5 py-1.5">
        <span className="text-transcript-caption">
          {tools.transcript_tools_command({}, { locale })}
        </span>
        {typeof cwd === "string" ? (
          <ToolCallRow.Badge mono>
            <span title={cwd} className="truncate">
              <span className="sr-only">
                {tools.transcript_tools_working_directory({}, { locale })}{" "}
              </span>
              {cwd}
            </span>
          </ToolCallRow.Badge>
        ) : null}
        {code !== undefined ? (
          <ToolCallRow.Badge mono tone={code ? "destructive" : "neutral"}>
            {tools.transcript_tools_exit_code({ code }, { locale })}
          </ToolCallRow.Badge>
        ) : null}
        {typeof command === "string" ? (
          <CopyIconButton
            className="ml-auto"
            value={command}
            copyLabel={tools.transcript_tools_copy_command({}, { locale })}
          />
        ) : null}
      </div>
      <div className="px-3 py-2">
        <CommandOutput message={message} />
      </div>
    </div>
  );
}

function CommandOutput({ message }: { message: UIMessage }) {
  const locale = useLocale();
  const command = message.toolInput?.command;
  const result = message.toolResult;
  const [choice, choose] = useDisclosureChoice("output");
  const expanded = choice === true;

  const output = result ? formatBashOutput(result) : "";
  const stderr = result?.stderr ?? "";
  const errorText = result?.error?.trim() === stderr.trim() ? "" : (result?.error ?? "");
  // Plain stdout is the payload that grows without bound (a verbose test run):
  // it renders through the bounded payload body with the truncation strip.
  if (output && !stderr && !errorText) {
    return (
      <div className="flex min-h-0 min-w-0 flex-col gap-1" data-testid="bash-content">
        {command ? (
          <DetailPre className="shrink-0 text-subtle" data-testid="bash-command">
            $ {String(command)}
          </DetailPre>
        ) : null}
        <DetailPayload
          aria-label={tools.transcript_tools_stdout({}, { locale })}
          downloadName="command-output.txt"
          text={output}
        />
      </div>
    );
  }

  // Lines do not bound a stream with one very long line, so each stream gets its own bounded body.
  if ([output, stderr, errorText].some(text => text.length > PAYLOAD_PREVIEW_MAX_CHARS)) {
    return (
      <OversizedBashOutput
        command={command}
        output={output}
        stderr={stderr}
        errorText={errorText}
      />
    );
  }

  return (
    <MixedBashOutput
      command={command}
      output={output}
      stderr={stderr}
      errorText={errorText}
      expanded={expanded}
      onToggle={() => choose(!expanded)}
    />
  );
}

function OversizedBashOutput({
  command,
  output,
  stderr,
  errorText,
}: {
  command: unknown;
  output: string;
  stderr: string;
  errorText: string;
}) {
  const locale = useLocale();
  return (
    <div className="flex min-w-0 flex-col gap-1" data-testid="bash-content">
      {command ? (
        <DetailPre className="shrink-0 text-subtle" data-testid="bash-command">
          $ {String(command)}
        </DetailPre>
      ) : null}
      {output ? (
        <DetailPayload
          aria-label={tools.transcript_tools_stdout({}, { locale })}
          data-testid="bash-stdout"
          downloadName="command-output.txt"
          text={output}
        />
      ) : null}
      {stderr ? (
        <DetailPayload
          aria-label={tools.transcript_tools_stderr({}, { locale })}
          className="text-destructive"
          data-testid="bash-stderr"
          downloadName="command-stderr.txt"
          text={stderr}
        />
      ) : null}
      {errorText ? (
        <DetailPayload
          aria-label={m.transcript_cards_error({}, { locale })}
          className="text-destructive"
          downloadName="command-error.txt"
          text={errorText}
        />
      ) : null}
    </div>
  );
}

function MixedBashOutput({
  command,
  output,
  stderr,
  errorText,
  expanded,
  onToggle,
}: {
  command: unknown;
  output: string;
  stderr: string;
  errorText: string;
  expanded: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();

  const outputLines = lineCount(output);
  const stderrLines = lineCount(stderr);
  const errorLines = lineCount(errorText);
  const totalLines = outputLines + stderrLines + errorLines;
  const overflow = totalLines > VISIBLE_OUTPUT_LINES;
  let remainingLines = VISIBLE_OUTPUT_LINES;
  const visibleOutput = clampLines(output, expanded, remainingLines);
  remainingLines = Math.max(0, remainingLines - outputLines);
  const visibleStderr = clampLines(stderr, expanded, remainingLines);
  remainingLines = Math.max(0, remainingLines - stderrLines);
  const visibleError = clampLines(errorText, expanded, remainingLines);

  return (
    <div className="flex min-w-0 flex-col gap-1" data-testid="bash-content">
      {command ? (
        <DetailPre className="text-subtle" data-testid="bash-command">
          $ {String(command)}
        </DetailPre>
      ) : null}
      <BashOutputLines output={visibleOutput} stderr={visibleStderr} errorText={visibleError} />
      {overflow ? (
        <button
          aria-expanded={expanded}
          type="button"
          onClick={onToggle}
          className="flex min-h-6 w-fit max-w-full items-center gap-1 rounded-xs px-1 text-left text-transcript-meta text-subtle transition-colors duration-base hover:bg-hover hover:text-fg focus-visible:shadow-focus-inset focus-visible:outline-none motion-reduce:transition-none"
        >
          <ChevronsUpDown aria-hidden="true" className="size-3 shrink-0" />
          {expanded
            ? m.transcript_cards_collapse({}, { locale })
            : m.transcript_cards_show_full_output_total_lines_lines(
                { total_lines: totalLines },
                { locale }
              )}
        </button>
      ) : null}
    </div>
  );
}

function BashOutputLines({
  output,
  stderr,
  errorText,
}: {
  output: string;
  stderr: string;
  errorText: string;
}) {
  const locale = useLocale();
  return output || stderr || errorText ? (
    <DetailPre>
      {output ? (
        <span aria-label={tools.transcript_tools_stdout({}, { locale })} data-testid="bash-stdout">
          {output}
        </span>
      ) : null}
      {output && (stderr || errorText) ? "\n" : null}
      {stderr ? (
        <span
          className="text-destructive"
          aria-label={tools.transcript_tools_stderr({}, { locale })}
          data-testid="bash-stderr"
        >
          {stderr}
        </span>
      ) : null}
      {stderr && errorText ? "\n" : null}
      {errorText ? <span className="text-destructive">{errorText}</span> : null}
    </DetailPre>
  ) : null;
}
