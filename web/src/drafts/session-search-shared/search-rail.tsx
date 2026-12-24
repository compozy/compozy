/**
 * The session list while its field has text: sessions by title in their groups, archived and Later
 * included, then the sessions where somebody said the words.
 */
import { Globe } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Icon, SearchInput } from "@compozy/ui";

import { SessionListGroupToggle } from "@/systems/session/components/session-list/session-list-group-toggle";
import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";
import { SessionListFilterButton } from "@/systems/session/components/session-list/session-list-filter";
import { useSessionListAgentOptions } from "@/systems/session/hooks/use-session-list-filter-sources";
import { DEFAULT_SESSION_LIST_FILTERS } from "@/systems/session/lib/session-list-filter";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";
import { buildSessionListThreads } from "@/systems/session/lib/session-list-threads";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";
import type { SessionPayload } from "@/systems/session/types";

import { ACTIVE, ARCHIVED, projectName, PROJECTS } from "../session-list-filter-kit/fixtures";
import { Threads } from "../session-list-filter-kit/tree";
import { TreeLookContext } from "../session-list-filter-kit/tree-look";
import { search } from "./engine";
import { goToMessage } from "./go-to-message";
import { SessionSearchNote } from "./notes";
import { SessionMessageResult } from "./result-row";
import type { IndexState, SearchAnswer } from "./types";

const noop = () => undefined;
const TEST_ID_PREFIX = "draft-rail";
const PROJECT_OPTIONS = Object.entries(PROJECTS).map(([id, name]) => ({ id, name }));
const NO_FOLDS = { has: () => false };
const ALL_FOLDS = { has: () => true };
const NOTHING: SearchAnswer = { terms: [], filters: [], sessions: [], messages: [], targets: [] };

export interface SearchRailProps {
  initialText?: string;
  initialShelf?: SessionListShelf;
  index?: IndexState;
  oldComputer?: string;
  currentRow?: string;
}

function byProject(sessions: readonly SessionPayload[]) {
  const groups = new Map<string, SessionPayload[]>();
  for (const session of sessions) {
    const name = projectName(session.workspace_id);
    groups.set(name, [...(groups.get(name) ?? []), session]);
  }
  return [...groups];
}

function ProjectGroups({
  sessions,
  folded,
  currentRow,
}: {
  sessions: readonly SessionPayload[];
  folded: boolean;
  currentRow?: string;
}) {
  const [closed, setClosed] = useState<ReadonlySet<string>>(() => new Set());
  return (
    <TreeLookContext
      value={{ currentRow: currentRow ?? null, folds: folded ? ALL_FOLDS : NO_FOLDS }}
    >
      {byProject(sessions).map(([name, rows]) => {
        const threads = buildSessionListThreads(rows, "");
        const shut = closed.has(name);
        return (
          <section className="flex shrink-0 flex-col gap-0.5" key={name}>
            <div className="flex min-h-7 min-w-0 items-center">
              <SessionListGroupToggle
                collapsed={shut}
                count={threads.length}
                identity={<span className="truncate font-medium text-fg">{name}</span>}
                onToggle={() =>
                  setClosed(names => {
                    const next = new Set(names);
                    if (!next.delete(name)) next.add(name);
                    return next;
                  })
                }
              />
            </div>
            {shut ? null : <Threads grouped threads={threads} />}
          </section>
        );
      })}
    </TreeLookContext>
  );
}

function MessageSection({ answer, text }: { answer: SearchAnswer; text: string }) {
  const [shut, setShut] = useState(false);
  if (answer.messages.length === 0) return null;
  return (
    <section aria-label="In messages" className="flex shrink-0 flex-col gap-0.5">
      <div className="flex min-h-7 min-w-0 items-center">
        <SessionListGroupToggle
          collapsed={shut}
          count={answer.messages.length}
          identity={<span className="truncate font-medium text-fg">In messages</span>}
          onToggle={() => setShut(value => !value)}
        />
      </div>
      {shut
        ? null
        : answer.messages.map(hit => (
            <button
              className="flex w-full min-w-0 items-start gap-2 rounded-md px-2 py-2.5 text-left outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
              key={hit.session.id}
              onClick={() => goToMessage(hit.session.id, text, hit.match.sequence)}
              type="button"
            >
              <SessionMessageResult hit={hit} size="list" />
            </button>
          ))}
    </section>
  );
}

export function SearchRail({
  initialText = "",
  initialShelf = "active",
  index = "ready",
  oldComputer,
  currentRow,
}: SearchRailProps) {
  const [text, setText] = useState(initialText);
  const [shelf, setShelf] = useState<SessionListShelf>(initialShelf);
  const agents = useSessionListAgentOptions();
  const archive = shelf === "archive";
  const active = text.trim() !== "";
  const found = active ? search(text, { archive: archive ? "only" : "include" }) : NOTHING;
  const answer = index === "unavailable" ? { ...found, messages: [] } : found;
  const sessions = active ? answer.sessions.map(hit => hit.session) : archive ? ARCHIVED : ACTIVE;
  const none = active && answer.sessions.length + answer.messages.length === 0;
  return (
    <aside
      aria-label="Sessions"
      className="flex h-full max-w-full shrink-0 flex-col overflow-hidden bg-sunken pt-1.5"
      style={{ width: SESSION_SIDEBAR_DEFAULT_WIDTH }}
    >
      <SessionListToolbar
        filter={
          <SessionListFilterButton
            agents={agents}
            filters={DEFAULT_SESSION_LIST_FILTERS}
            onChange={noop}
            projects={PROJECT_OPTIONS}
            testIdPrefix={TEST_ID_PREFIX}
          />
        }
        foldAll={null}
        groupBy="project"
        groupByOptions={["none", "project", "profile"]}
        onFoldAllChange={noop}
        onGroupByChange={noop}
        onNewSession={noop}
        onShelfChange={setShelf}
        onShowEmptyProjectsChange={noop}
        onSortChange={noop}
        shelf={shelf}
        showEmptyProjects={false}
        sort="created"
        testIdPrefix={TEST_ID_PREFIX}
      />
      <div className="px-3 pb-1.5">
        <SearchInput
          aria-label="Search sessions"
          containerClassName="min-w-0"
          onChange={setText}
          onKeyDown={event => {
            if (event.key === "Escape") setText("");
          }}
          placeholder="Search titles and messages"
          value={text}
        />
      </div>
      {active ? (
        <SessionSearchNote className="px-4 pt-0 pb-2" index={index} oldComputer={oldComputer} />
      ) : null}
      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-2.5 pt-0.5 pb-3">
        <ProjectGroups
          currentRow={currentRow}
          folded={!active}
          key={`${shelf}:${active}`}
          sessions={sessions}
        />
        <MessageSection answer={answer} text={text} />
        {none ? (
          <p className="px-2 py-2 text-small-body text-muted-foreground" role="status">
            {archive ? "No archived sessions match" : "No sessions match"} “{text.trim()}”
          </p>
        ) : null}
        {active && archive ? (
          <Button
            className="shrink-0 justify-start gap-2 px-2 text-muted-foreground"
            onClick={() => setShelf("active")}
            size="sm"
            type="button"
            variant="quiet"
          >
            <Icon as={Globe} size="sm" />
            Search all sessions
          </Button>
        ) : null}
      </div>
    </aside>
  );
}
