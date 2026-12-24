import { useLocale } from "@compozy/i18n/react";

import { taskMembers } from "../../../lib/team-run/identity";
import type { TeamNav, TeamRun } from "../../../lib/team-run/types";
import { workStateWord } from "../../../lib/team-run/work-state";
import { MemberMark } from "../parts/member-mark";
import { StateMark } from "../parts/state-badge";

/** Finished and closed tasks with what each one produced. */
export function TaskResults({ run, nav }: { run: TeamRun; nav: TeamNav }) {
  const locale = useLocale();
  return (
    <ul className="m-0 flex list-none flex-col p-2">
      {taskMembers(run).map(member => (
        <li key={member.name}>
          <button
            className="flex w-full items-start gap-3 rounded-md px-2 py-2 text-left outline-none transition-colors duration-fast ease-out enabled:hover:bg-surface-2 focus-visible:shadow-focus-inset"
            disabled={!member.part}
            onClick={() => nav.openMember(member.name)}
            type="button"
          >
            <StateMark
              className="mt-0.5"
              label={workStateWord(member.state, locale, member.stateText)}
              state={member.state}
            />
            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="text-small-body font-medium wrap-anywhere text-fg">
                {member.task || member.name}
              </span>
              {member.headline ? (
                <span className="text-meta wrap-anywhere text-muted-foreground">
                  {member.headline}
                </span>
              ) : null}
            </span>
            <span className="flex shrink-0 items-center gap-1.5 pt-0.5 text-meta text-subtle">
              <span
                className="hidden max-w-32 truncate @min-[30rem]/team-panel:inline"
                title={member.name}
              >
                {member.name}
              </span>
              <MemberMark name={member.name} size={18} />
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}
