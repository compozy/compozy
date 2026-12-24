import type { Meta, StoryObj } from "@storybook/react-vite";

import { cn } from "@compozy/ui";

import { CenteredSurface } from "@/storybook/story-layout";
import {
  searchSessionFixtures,
  sessionSearchFixtures,
  sessionSearchProjects,
  sessionSearchTalkFixtures,
} from "@/systems/session/mocks";

import {
  sessionSearchListView,
  sessionSearchMessageView,
  sessionSearchTargetView,
  sessionSearchTitleView,
  type SessionSearchResultView,
} from "../../../lib/session-search-row";
import { SessionSearchResultRow, type SessionSearchResultSize } from "../session-search-result-row";

const ANSWER = searchSessionFixtures(sessionSearchFixtures, "gateway timeout");
const PROJECT_NAMES = new Map<string, string>(
  Object.entries(sessionSearchProjects).map(([name, id]) => [id, name])
);

function place(session: { workspace_id?: string }) {
  return PROJECT_NAMES.get(session.workspace_id ?? "");
}

interface ListedResult {
  readonly id: string;
  readonly view: SessionSearchResultView;
}

const RESULTS: readonly ListedResult[] = [
  ...ANSWER.sessions.map(row => ({
    id: row.session.id,
    view: sessionSearchTitleView(row, { place: place(row.session) }),
  })),
  ...ANSWER.messages.map(row => ({
    id: row.session.id,
    view: sessionSearchMessageView(row, { place: place(row.session) }),
  })),
];

const LISTED: readonly ListedResult[] = sessionSearchFixtures.map(({ session }) => ({
  id: session.id,
  view: sessionSearchListView(session, { place: place(session) }),
}));

function usedBy(text: string): ListedResult[] {
  const { targets, query } = searchSessionFixtures(sessionSearchTalkFixtures, text);
  return targets.map(row => ({
    id: row.session.id,
    view: sessionSearchTargetView(row, query, { place: place(row.session) }),
  }));
}

const USED: readonly ListedResult[] = [...usedBy("file:tokens.css"), ...usedBy("cmd:gate-full")];

const WIDTH: Record<SessionSearchResultSize, string> = {
  root: "w-[720px]",
  view: "w-[720px]",
  list: "w-[300px]",
};

function ResultList({
  results,
  size,
}: {
  results: readonly ListedResult[];
  size: SessionSearchResultSize;
}) {
  return (
    <CenteredSurface>
      <ul className={cn("flex flex-col", WIDTH[size])}>
        {results.map(({ id, view }) => (
          <li className="flex items-center gap-3 px-3 py-2.5" key={id}>
            <SessionSearchResultRow result={view} size={size} />
          </li>
        ))}
      </ul>
    </CenteredSurface>
  );
}

/** One result of a session search, in the three places that show it. */
const meta: Meta<typeof ResultList> = {
  title: "systems/session/components/SessionSearch/ResultRow",
  component: ResultList,
  parameters: { layout: "centered" },
  args: { results: RESULTS },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** The palette root: one line of the sentence. */
export const Root: Story = { args: { size: "root" } };

/** A full list: two lines of the sentence. */
export const View: Story = { args: { size: "view" } };

/** A narrow column: the state of the session takes the place of the agent. */
export const List: Story = { args: { size: "list" } };

/** Sessions without a search: nothing is marked and nothing is quoted. */
export const WithoutText: Story = { args: { results: LISTED, size: "view" } };

/** The file or the command that each session used, with the number of uses. */
export const FilesAndCommands: Story = { args: { results: USED, size: "view" } };
