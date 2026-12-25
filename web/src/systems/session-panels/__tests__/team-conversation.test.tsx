// Suite: Conversation tab of the team panel (US-010, US-011, UT-050, UT-051, UT-052)
// Invariant: the list draws what the program sends, in its order; an empty list says why it is empty;
// the text field is there only while somebody can read; the tab counts only what is for the operator,
// from the counts of the tree; a jump ends at its message; an open message shows all its images; and
// only an open question offers an answer.
// Boundary IN: the real panel body, its view state and the mappers, over the blocks of the program.
// Boundary OUT: transport (panel session suite), VirtualList internals (its own suite), the filters
// and the counts of the program (Go suite of the extension).
import { UIProvider } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { SessionPanelFrame } from "../components/session-panel-frame";
import { TeamPanel } from "../components/team/team-panel";
import { teamTabItem } from "../components/team/team-tabs";
import { PanelBlockHostContext } from "../contexts/panel-block-context";
import { TeamPartsContext } from "../contexts/team-parts-context";
import { useTeamNav } from "../hooks/use-team-nav";
import { toTeamRun } from "../lib/team-run/to-team-run";
import type { TeamMessage, TeamMessageKind } from "../lib/team-run/conversation-types";
import type { TeamAttention, TeamRun, TeamTabId } from "../lib/team-run/types";
import {
  conversationOf,
  DEFAULT_QUERY,
  feedBlock,
  nextQuery,
  notesParts,
  type FeedPayload,
} from "../mocks/team-run/conversation-program";
import { FIXTURE_NAV, fixtureHost } from "../mocks/team-run/host";
import { TEAM_NOW } from "../mocks/team-run/members";
import { teamMessages } from "../mocks/team-run/messages";
import { DELIVERED_RUN } from "../mocks/team-run/results";
import { PAUSED_RUN, STARTING_RUN, WORKING_RUN } from "../mocks/team-run/runs";
import { SIZE_NOTICE, teamNotice, teamTree } from "../mocks/team-run/tree";
import { teamPartsLogic } from "../stores/team-parts-store";
import type { PanelPart, PanelTab } from "../types";

function message(
  number: number,
  kind: TeamMessageKind,
  from = "s1-stream",
  to = "lead"
): TeamMessage {
  const headline = `Message ${number}`;
  return {
    type: "message",
    number,
    at: TEAM_NOW - (100 - number) * 1_000,
    from,
    to: [to],
    kind,
    headline,
    body: { text: headline, truncated: false },
    receipts: [],
    images: [],
  };
}

interface PanelProps {
  run: TeamRun;
  messages: readonly TeamMessage[];
  /** The number of messages that fill the page of a jump. */
  jumpPage?: number;
  /** The answer of the program for the complete text of a message. */
  textPart?: PanelPart;
}

/** The panel over a program that applies each filter and each search. */
function Panel({ run, messages, jumpPage, textPart }: PanelProps) {
  const [client] = useState(() => new QueryClient());
  const [tab, setTab] = useState<TeamTabId>("messages");
  const { nav, member, focus, closeMember } = useTeamNav({
    selectTab: next => setTab(next),
    openSession: FIXTURE_NAV.openSession,
  });
  const [query, setQuery] = useState(DEFAULT_QUERY);
  const [parts] = useState(() => {
    const store = teamPartsLogic.createStore({ entries: notesParts({ messages }) });
    if (textPart) store.trigger.treeArrived({ part: textPart });
    return store;
  });
  const host = fixtureHost({
    sendEvent: (handler, args = []) => {
      const payload = args[0] as FeedPayload;
      const { first } = payload;
      const full = payload.citation && first !== undefined && jumpPage !== undefined;
      const sent = full ? { ...payload, last: first + jumpPage - 1 } : payload;
      setQuery(held => nextQuery(held, handler, sent, messages));
    },
  });
  return (
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="always" skipAnimations>
        <PanelBlockHostContext value={host}>
          <TeamPartsContext value={parts}>
            <TeamPanel
              closeMember={closeMember}
              focus={focus}
              member={member}
              nav={nav}
              now={TEAM_NOW}
              run={{ ...run, conversation: conversationOf({ run, messages, query }) }}
              tab={tab}
            />
          </TeamPartsContext>
        </PanelBlockHostContext>
      </UIProvider>
    </QueryClientProvider>
  );
}

function renderConversation(
  run: TeamRun,
  messages: readonly TeamMessage[],
  options: Pick<PanelProps, "jumpPage" | "textPart"> = {}
) {
  render(<Panel messages={messages} run={run} {...options} />);
  return userEvent.setup();
}

function textField() {
  return screen.queryByRole("textbox", { name: /^Message the swarm/ });
}

/** The numbers of the messages and the names of the rows of notes, from top to bottom. */
function drawnRows(): readonly string[] {
  const rows = screen
    .getByRole("feed", { name: "Messages, newest last" })
    .querySelectorAll<HTMLElement>('[data-message], [data-testid="team-notes"] > button');
  return Array.from(rows, row => row.dataset.message ?? row.textContent ?? "");
}

beforeEach(() => {
  // jsdom has no layout. Each row gets a height, and the list has room for all of them.
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (
    this: HTMLElement
  ) {
    return this.dataset.slot === "virtual-list" ? 4_000 : 60;
  });
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(640);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(4_000);
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("states of the list [UT-050]", () => {
  it("Should say who writes first when there is no message, and let the operator write", () => {
    renderConversation(STARTING_RUN, []);

    expect(screen.getByText(/^No messages yet\. The lead writes here/)).toBeVisible();
    expect(screen.queryByRole("feed")).not.toBeInTheDocument();
    expect(textField()).toBeEnabled();
  });

  it("Should show only the notice when the messages are over the size limit of the panel", () => {
    const run = toTeamRun(teamTree({ blocks: { messages: [teamNotice("messages")] } }));
    if (!run) throw new Error("the tree has no team presentation");
    renderConversation(run, []);

    expect(screen.getByText(SIZE_NOTICE)).toBeVisible();
    expect(screen.queryByText(/^No messages yet/)).not.toBeInTheDocument();
    expect(textField()).not.toBeInTheDocument();
  });

  it("Should name the search that found nothing and show the messages again after it", async () => {
    const user = renderConversation(WORKING_RUN, teamMessages(WORKING_RUN));

    await user.click(screen.getByRole("button", { name: "Search messages" }));
    await user.type(screen.getByRole("searchbox", { name: "Search messages" }), "invoice");
    expect(await screen.findByText("No message contains “invoice”.")).toBeVisible();
    expect(screen.queryByRole("feed")).not.toBeInTheDocument();

    const result = within(screen.getByTestId("team-conversation-no-result"));
    await user.click(result.getByRole("button", { name: "Clear search" }));
    await waitFor(() => expect(drawnRows()).toContain("131"));
  });

  it("Should have no text field after the end of the swarm", () => {
    renderConversation(DELIVERED_RUN, teamMessages(DELIVERED_RUN));

    expect(screen.getByRole("feed")).toBeVisible();
    expect(textField()).not.toBeInTheDocument();
    expect(screen.getByText(/^The swarm is finished\. Write to the lead/)).toBeVisible();
  });

  it("Should tell when the members of a paused swarm read the message", () => {
    renderConversation(PAUSED_RUN, teamMessages(PAUSED_RUN));

    expect(
      screen.getByText("The swarm is paused. Members read your message when it continues.")
    ).toBeVisible();
    expect(textField()).toBeEnabled();
  });
});

describe("highlights and the notes between them [UT-051]", () => {
  const NOTES = Array.from({ length: 12 }, (_, index) => index + 2);
  const MESSAGES = [
    message(1, "handoff", "lead", "s1-stream"),
    ...NOTES.map(number => message(number, "note")),
    message(14, "decision", "review-fable"),
    message(15, "note"),
    message(16, "result"),
  ];

  it("Should draw the highlights and the rows of notes in the order of the tree", async () => {
    renderConversation(WORKING_RUN, MESSAGES);

    await waitFor(() => expect(drawnRows()).toEqual(["1", "12 notes", "14", "1 note", "16"]));
  });

  it("Should open a row of 12 notes in its place and close it again", async () => {
    const user = renderConversation(WORKING_RUN, MESSAGES);
    await user.click(await screen.findByRole("button", { name: "12 notes" }));

    const open = await screen.findByRole("button", {
      name: "12 notes from s1-stream",
      expanded: true,
    });
    expect(drawnRows()).toEqual([
      "1",
      "12 notes from s1-stream",
      ...NOTES.map(String),
      "14",
      "1 note",
      "16",
    ]);

    await user.click(open);
    expect(drawnRows()).toHaveLength(5);
  });
});

function bubble(number: number): HTMLElement {
  const row = screen.getByRole("feed").querySelector<HTMLElement>(`[data-message="${number}"]`);
  if (!row) throw new Error(`message ${number} is not in the list`);
  return row;
}

describe("name of the author", () => {
  it("Should keep a member with the name you apart from the operator", async () => {
    const members = WORKING_RUN.members.map(member =>
      member.name === "s1-stream" ? { ...member, name: "you" } : member
    );
    renderConversation({ ...WORKING_RUN, members }, [
      message(1, "decision", "you", "s2-native"),
      message(2, "decision", "operator", "you"),
      { ...message(3, "decision", "operator", "you"), fromPanel: true },
    ]);
    await waitFor(() => expect(drawnRows()).toEqual(["1", "2", "3"]));

    expect(within(bubble(1)).getByText("you")).toBeVisible();
    expect(within(bubble(1)).getByRole("button", { name: "Open you" })).toBeEnabled();
    expect(within(bubble(2)).getByText("Operator")).toBeVisible();
    expect(within(bubble(3)).getByText("You")).toBeVisible();
    expect(within(bubble(3)).getByText("you")).toBeVisible();
    expect(within(bubble(3)).queryByRole("button", { name: "Open you" })).not.toBeInTheDocument();
  });
});

describe("names of a mention", () => {
  it("Should scroll to a name for the keyboard and stay still under the pointer", async () => {
    const user = renderConversation(WORKING_RUN, teamMessages(WORKING_RUN));
    await user.type(screen.getByRole("textbox", { name: /^Message the swarm/ }), "@");
    const names = within(await screen.findByRole("listbox")).getAllByRole("option");
    const [, second, third] = names;
    if (!second || !third) throw new Error("the fixture needs three names");
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView");

    await user.hover(third);
    expect(third).toHaveAttribute("aria-selected", "true");
    expect(scroll).not.toHaveBeenCalled();

    await user.keyboard("{ArrowUp}");
    expect(second).toHaveAttribute("aria-selected", "true");
    expect(scroll.mock.contexts.at(-1)).toBe(second);
  });
});

describe("jump to a message", () => {
  it("Should show the message when long messages fill the page before it", async () => {
    const messages = Array.from({ length: 120 }, (_, index) => message(index + 1, "decision"));
    messages[119] = { ...message(120, "decision"), replyTo: 41 };
    const user = renderConversation(WORKING_RUN, messages, { jumpPage: 10 });
    await waitFor(() => expect(drawnRows()).toContain("120"));
    expect(drawnRows()).not.toContain("41");

    await user.click(within(bubble(120)).getByRole("button", { name: /^Go to the earlier/ }));

    await waitFor(() => expect(drawnRows()).toContain("41"));
  });
});

describe("images of an open message", () => {
  it("Should show the images that the size limit removed from the list", async () => {
    const ref = "text:sw_1:message:10";
    const [first, second] = teamMessages(DELIVERED_RUN)
      .flatMap(({ images }) => images)
      .filter(({ id }, index, all) => all.findIndex(image => image.id === id) === index);
    if (!first || !second) throw new Error("the fixture needs two images");
    const cut: TeamMessage = {
      ...message(10, "result"),
      body: { text: "Message 10", truncated: true, part: ref },
      images: [first],
    };
    const media = [first, second].map(({ asset, title }) => ({ asset, caption: title }));
    const user = renderConversation(WORKING_RUN, [cut], {
      textPart: { ref, text: "Message 10", media },
    });

    await user.click(await screen.findByRole("button", { name: "Message 10" }));

    const reader = within(await screen.findByTestId("team-message-reader"));
    expect(
      await reader.findByRole("button", { name: `Open the image ${second.title}` })
    ).toBeVisible();
    expect(reader.getAllByRole("button", { name: /^Open the image/ })).toHaveLength(2);
  });
});

describe("questions of one member", () => {
  const question = (id: string, title: string): TeamAttention => ({
    id,
    code: "question",
    title,
    member: "s2-native",
    actions: [],
  });
  // The program answered 10 and got 41 after the last Overview that this panel has.
  const ASKED = [10, 20, 30, 41].map(number => ({
    ...message(number, "question", "s2-native", "operator"),
    open: number !== 10,
  }));
  const OLD_ITEMS = [question("10", "Which name?"), question("20", "Which schema?")];
  const RUN: TeamRun = {
    ...WORKING_RUN,
    attention: [...OLD_ITEMS, question("30", "Which port?")],
  };

  const answer = (number: number) =>
    within(bubble(number)).queryByRole("button", { name: "Answer" });

  it("Should offer an answer only for the open ones, and open the one of the message", async () => {
    const user = renderConversation(RUN, ASKED);
    await waitFor(() => expect(drawnRows()).toEqual(["10", "20", "30", "41"]));

    expect(answer(10)).toBeNull();
    expect(within(bubble(10)).queryByText("Needs you")).toBeNull();
    expect(answer(20)).toBeVisible();
    expect(answer(41)).toBeVisible();

    await user.click(within(bubble(30)).getByRole("button", { name: "Answer" }));

    expect(await screen.findByTestId("team-need-30")).toBeVisible();
    expect(screen.getByTestId("team-need-row-20")).toBeVisible();
  });

  it.each([
    { items: "two other items", attention: OLD_ITEMS },
    { items: "one other item", attention: OLD_ITEMS.slice(0, 1) },
  ])("Should open no item when Overview has only $items", async ({ attention }) => {
    const user = renderConversation({ ...WORKING_RUN, attention }, ASKED);
    await waitFor(() => expect(drawnRows()).toContain("41"));

    await user.click(within(bubble(41)).getByRole("button", { name: "Answer" }));

    const needs = within(await screen.findByTestId("team-needs"));
    expect(needs.getAllByTestId(/^team-need-row-/)).toHaveLength(attention.length);
    expect(needs.queryByRole("group")).toBeNull();
    await user.click(needs.getByTestId("team-need-row-10"));
    expect(needs.getByTestId("team-need-10")).toBeVisible();
  });
});

describe("mark of the tab [UT-052]", () => {
  // The page has two messages for the operator. The marks come from the tree, so they do not count.
  const PAGE = [
    message(1, "question", "s2-native", "operator"),
    message(2, "note"),
    message(3, "result", "lead", "operator"),
  ];

  function renderTab(marks: Pick<PanelTab, "badge" | "unread">) {
    const feed = feedBlock({ run: WORKING_RUN, messages: PAGE, unreadFrom: 1 });
    const tree = teamTree({ blocks: { messages: [feed] } });
    const run = toTeamRun({
      ...tree,
      tabs: tree.tabs?.map(tab => (tab.id === "messages" ? { ...tab, ...marks } : tab)),
    });
    if (!run) throw new Error("the tree has no team presentation");
    render(
      <UIProvider>
        <SessionPanelFrame
          activeTab="overview"
          icon="network"
          onClose={() => undefined}
          tabs={run.tabs.map(tab => teamTabItem(tab, "en"))}
          title="Swarm"
        >
          {null}
        </SessionPanelFrame>
      </UIProvider>
    );
    return screen.getByRole("tab", { name: /Conversation/ });
  }

  it.each([
    { name: "a dot for talk between members", marks: { unread: true }, text: "New messages" },
    { name: "a count for the operator", marks: { badge: 5, unread: true }, text: "5" },
    { name: "nothing when each message is read", marks: {}, text: "" },
  ])("Should show $name", ({ marks, text }) => {
    expect(renderTab(marks)).toHaveTextContent(new RegExp(`^Conversation\\s*${text}$`));
  });
});
