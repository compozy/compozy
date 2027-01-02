import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_subagents";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { PropertyRow } from "@compozy/ui";

import { useSubagentPlacedText } from "../../hooks/use-subagent-placed-text";
import { SubagentComputerTag } from "./subagent-computer-tag";
import type { SubagentAbsentView, SubagentView } from "./types";

function listedNames(names: readonly string[], total: number, locale: Locale): string {
  const listed = names.join(", ");
  const count = total - names.length;
  return count > 0
    ? m.session_subagents_names_and_more({ names: listed, count }, { locale })
    : listed;
}

/** `Skills: deploy · MCP servers: figma`: a kind without an absent name is not listed. */
function absentText(absent: SubagentAbsentView, locale: Locale): string {
  const { mcp_servers, mcp_servers_total, skills, skills_total } = absent;
  const parts: string[] = [];
  if (skills_total > 0) {
    const names = listedNames(skills, skills_total, locale);
    parts.push(m.session_subagents_absent_skills({ names }, { locale }));
  }
  if (mcp_servers_total > 0) {
    const names = listedNames(mcp_servers, mcp_servers_total, locale);
    parts.push(m.session_subagents_absent_mcp_servers({ names }, { locale }));
  }
  return parts.join(" · ");
}

function LocationFact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <PropertyRow
      className="grid-cols-[6.5rem_minmax(0,1fr)] items-start"
      label={label}
      variant="facts"
    >
      <span className="min-w-0 text-pretty wrap-anywhere whitespace-normal">{children}</span>
    </PropertyRow>
  );
}

/** Where the subagent runs, with which account and why, and what that computer does not have. */
export function SubagentLocationFacts({ subagent }: { subagent: SubagentView }) {
  const locale = useLocale();
  const placed = useSubagentPlacedText(subagent);
  const { computer } = subagent;
  if (!computer && placed === null) return null;
  return (
    <div className="flex flex-col gap-1" data-slot="subagent-location-facts">
      {computer ? (
        <LocationFact label={m.session_subagents_computer({}, { locale })}>
          <SubagentComputerTag className="text-micro text-fg-2" subagent={subagent} />
        </LocationFact>
      ) : null}
      {computer?.account_label ? (
        <LocationFact label={m.session_subagents_account({}, { locale })}>
          {computer.account_label}
        </LocationFact>
      ) : null}
      {placed === null ? null : (
        <LocationFact label={m.session_subagents_placed({}, { locale })}>{placed}</LocationFact>
      )}
      {computer?.absent ? (
        <LocationFact
          label={m.session_subagents_not_on_computer({ computer: computer.name }, { locale })}
        >
          {absentText(computer.absent, locale)}
        </LocationFact>
      ) : null}
    </div>
  );
}
