import { useLocale } from "@compozy/i18n/react";
import { Folder } from "@compozy/ui/icons";

import { AgentIdentityMark } from "@/systems/agent/components/agent-identity-mark";

import type { SessionSearchSuggestionOption } from "../../lib/session-search-suggestions";

export interface SessionSearchSuggestionProps {
  suggestion: SessionSearchSuggestionOption;
  /** The sessions that stay with this value. `null` while nothing counts them. */
  count: number | null;
  /** There are more of them than the count. */
  truncated?: boolean;
}

/** One value of a filter, with what it leaves. It draws the content of the row only. */
export function SessionSearchSuggestion({
  suggestion,
  count,
  truncated = false,
}: SessionSearchSuggestionProps) {
  const locale = useLocale();
  const { key, value, label } = suggestion;
  return (
    <>
      {key === "agent" ? (
        <AgentIdentityMark aria-hidden="true" name={value} quietIdle size={20} />
      ) : null}
      {key === "project" ? (
        <span className="grid size-5 shrink-0 place-items-center">
          <Folder aria-hidden="true" className="size-4 text-subtle" />
        </span>
      ) : null}
      <span className="min-w-0 truncate leading-5">{label}</span>
      {count === null ? null : (
        <span className="ms-auto shrink-0 text-eyebrow text-subtle tabular-nums">
          {count.toLocaleString(locale)}
          {truncated ? "+" : ""}
        </span>
      )}
    </>
  );
}
