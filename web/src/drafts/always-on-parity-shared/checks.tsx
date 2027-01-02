/** Recent checks, in words. An incomplete one names the tool that did not answer. */
import { TriangleAlert } from "@compozy/ui/icons";

import { Disclosure, Eyebrow } from "@compozy/ui";

import { CheckInToolCallRows } from "@/systems/agent/companion-view";
import type { CheckInToolCall } from "@/systems/agent/lib/agent-check-in-tool-calls";

import { COMPANION_COPY } from "./companion-copy";
import { useDraftCopy } from "./hooks/use-draft-copy";
import type { DraftLocale } from "./locale";

interface Check {
  at: string;
  line: string;
  gap?: string;
}

const CHECKS: Record<DraftLocale, readonly Check[]> = {
  en: [
    { at: "15:30", line: "1 new item in the card of today" },
    { at: "15:00", line: "Nothing new" },
    { at: "14:30", line: "Nothing new" },
    { at: "14:00", line: "Ana answered, but did not approve" },
  ],
  "pt-BR": [
    { at: "15:30", line: "1 item novo no cartão de hoje" },
    { at: "15:00", line: "Nada novo" },
    { at: "14:30", line: "Nada novo" },
    { at: "14:00", line: "Ana respondeu, mas não aprovou" },
  ],
};

const GAP: Record<DraftLocale, Check> = {
  en: {
    at: "15:30",
    line: "Incomplete",
    gap: "Sentry did not answer: search issues. Gmail and Calendar answered. The next check at 16:00 tries again.",
  },
  "pt-BR": {
    at: "15:30",
    line: "Incompleta",
    gap: "O Sentry não respondeu: buscar issues. O Gmail e a Agenda responderam. A verificação das 16:00 tenta de novo.",
  },
};

function call(seq: number, tool: string, server: string, failed = false) {
  return {
    seq,
    tool_id: `mcp__${server}__${tool}`,
    mcp_server: server,
    access: "read",
    decision: "allowed",
    outcome: failed ? "error" : "ok",
    error_code: failed ? "timeout" : "",
    duration_ms: failed ? 30_000 : 640 + seq * 210,
    matched_read_ids: [],
  } as unknown as CheckInToolCall;
}

const CALLS = [
  call(1, "search_threads", "gmail"),
  call(2, "list_events", "calendar"),
  call(3, "search_issues", "sentry", true),
  call(4, "search_issues", "sentry", true),
];

export function ChecksSection({ incomplete, empty }: { incomplete?: boolean; empty?: boolean }) {
  const t = useDraftCopy(COMPANION_COPY);
  const day = useDraftCopy(CHECKS);
  const gap = useDraftCopy(GAP);
  const checks = incomplete ? [gap, ...day.slice(1)] : day;
  return (
    <section aria-label={t.checks} className="flex flex-col gap-3 p-4" id="checks">
      <Eyebrow className="text-fg">{t.checks}</Eyebrow>
      {empty ? (
        <p className="text-small-body text-muted-foreground">{t.checksEmpty}</p>
      ) : (
        <ul className="flex flex-col gap-3 text-small-body">
          {checks.map(check => (
            <li className="flex gap-3" key={check.at}>
              <span className="w-9 shrink-0 text-muted-foreground tabular-nums">{check.at}</span>
              <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                <span className="flex items-center gap-1.5 text-fg">
                  {check.gap ? (
                    <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
                  ) : null}
                  {check.line}
                </span>
                {check.gap ? (
                  <>
                    <p className="text-pretty text-fg-2">{check.gap}</p>
                    <Disclosure
                      contentProps={{ className: "-ms-12" }}
                      label={t.calls(CALLS.length)}
                    >
                      <CheckInToolCallRows calls={CALLS} />
                    </Disclosure>
                  </>
                ) : null}
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
