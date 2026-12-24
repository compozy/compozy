import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { buttonVariants, cn } from "@compozy/ui";
import {
  CircleCheck,
  CircleDashed,
  CircleSlash,
  ExternalLink,
  type LucideIcon,
} from "@compozy/ui/icons";

import { formatTeamDuration } from "../../../lib/team-run/format";
import { resultHref } from "../../../lib/team-run/links";
import { runLength } from "../../../lib/team-run/run-facts";
import type { TeamOutcome, TeamResult, TeamRun } from "../../../lib/team-run/types";

interface OutcomeLook {
  icon: LucideIcon;
  ink: string;
}

/** Only a delivery is green. The other outcomes are facts, not problems. */
function outcomeLook(outcome: TeamOutcome | undefined): OutcomeLook {
  switch (outcome) {
    case "delivered":
      return { icon: CircleCheck, ink: "text-success" };
    case "partly":
      return { icon: CircleDashed, ink: "text-fg-strong" };
    case "cancelled":
      return { icon: CircleSlash, ink: "text-muted-foreground" };
    case undefined:
      return { icon: CircleCheck, ink: "text-fg-strong" };
  }
}

function outcomeWord(outcome: TeamOutcome | undefined, locale: Locale): string {
  switch (outcome) {
    case "delivered":
      return m.swarm_overview_outcome_delivered({}, { locale });
    case "partly":
      return m.swarm_overview_outcome_partly({}, { locale });
    case "cancelled":
      return m.swarm_overview_outcome_cancelled({}, { locale });
    case undefined:
      return m.swarm_overview_outcome_none({}, { locale });
  }
}

/** The links and the proof. Without both, no space stays for them. */
function OutcomeProof({ result }: { result: TeamResult }) {
  const links = result.links.flatMap(link => {
    const href = resultHref(link.url);
    return href ? [{ label: link.label || href, href }] : [];
  });
  if (links.length === 0 && !result.proof) return null;
  return (
    <div className="flex flex-wrap items-center gap-2" data-testid="team-result-proof">
      {links.map((link, index) => (
        <a
          className={buttonVariants({ size: "sm", variant: index === 0 ? "primary" : "secondary" })}
          href={link.href}
          key={link.href}
          rel="noopener noreferrer"
          target="_blank"
        >
          {index === 0 ? <ExternalLink aria-hidden="true" /> : null}
          {link.label}
        </a>
      ))}
      {result.proof ? (
        <span className="ml-1 text-meta wrap-anywhere text-muted-foreground">{result.proof}</span>
      ) : null}
    </div>
  );
}

/** What came out: the word of the lead, one sentence, and the proof. */
export function OutcomeCard({ run, result }: { run: TeamRun; result: TeamResult }) {
  const locale = useLocale();
  const { icon: Icon, ink } = outcomeLook(result.outcome);
  const length = run.endedAt === undefined ? undefined : runLength(run, run.endedAt);
  return (
    <section
      aria-label={m.swarm_overview_result({}, { locale })}
      className="flex flex-col gap-4 rounded-lg bg-card p-4 shadow-card"
      data-outcome={result.outcome ?? "none"}
      data-testid="team-outcome"
    >
      <div className="flex flex-col gap-1.5">
        <div className="flex items-baseline justify-between gap-3">
          <h2
            className={cn(
              "m-0 flex items-center gap-2.5 text-display-2xl font-medium tracking-tight",
              ink
            )}
          >
            <Icon aria-hidden="true" className="size-6 shrink-0" />
            {outcomeWord(result.outcome, locale)}
          </h2>
          {run.endedAt === undefined || length === undefined ? null : (
            <span className="shrink-0 text-meta text-subtle tabular-nums">
              {m.swarm_overview_run_length(
                { time: formatTeamDuration(length, locale) },
                { locale }
              )}
            </span>
          )}
        </div>
        <p className="m-0 text-body wrap-anywhere text-fg" data-testid="team-sentence">
          {result.sentence || m.swarm_overview_result_no_sentence({}, { locale })}
        </p>
      </div>
      <OutcomeProof result={result} />
    </section>
  );
}
