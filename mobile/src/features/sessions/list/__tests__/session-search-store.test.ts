// Invariant: a search never shows the answer to older words, and never loses a loaded session.
// Owning layer: the search store of the session list.
import { fixtureSessionSummary } from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus, minutesAgo } from "@/data/fixtures";
import type { SessionListPage, SessionsApi } from "@/data/sessions";

import type { ComputerSessions } from "../session-list-model";
import {
  SEARCH_DELAY_MS,
  SessionSearchStore,
  withMatches,
  type SearchRead,
} from "../session-search-store";

const session = (id: string, name = id) =>
  fixtureSessionSummary({ id, name, updated_at: minutesAgo(5) });
const read = (text: string, profile: string | null = "default"): SearchRead[] => [
  { computerId: "cmp_studio", profile, order: { sort: "name" }, query: { text } },
];

function setup() {
  const answers: ((page: SessionListPage) => void)[] = [];
  const list = jest.fn<ReturnType<SessionsApi["list"]>, Parameters<SessionsApi["list"]>>(
    () => new Promise(resolve => answers.push(resolve))
  );
  const store = new SessionSearchStore({ list });
  const stop = store.subscribe(() => undefined);
  const found = () =>
    store
      .getSnapshot()
      .matches.get("cmp_studio")
      ?.sessions.map(({ id }) => id) ?? [];
  return { store, stop, list, answers, found };
}

const advance = (ms: number) => jest.advanceTimersByTimeAsync(ms);

beforeEach(() => {
  jest.useFakeTimers({ now: FIXTURE_NOW });
});

afterEach(() => {
  jest.useRealTimers();
});

describe("SessionSearchStore", () => {
  it("Should read once for words that the user types without a pause", async () => {
    const { store, stop, list, answers, found } = setup();
    store.search(read("re"));
    await advance(SEARCH_DELAY_MS - 1);
    store.search(read("refund"));
    expect(store.getSnapshot().searching).toBe(true);
    await advance(SEARCH_DELAY_MS);

    expect(list).toHaveBeenCalledTimes(1);
    expect(list.mock.calls[0]![1]).toMatchObject({
      profile: "default",
      order: { sort: "name" },
      query: { text: "refund" },
    });
    answers[0]!({ sessions: [session("old")], nextCursor: null });
    await advance(0);
    expect(found()).toEqual(["old"]);
    expect(store.getSnapshot().searching).toBe(false);
    stop();
  });

  it("Should drop the answer to older words", async () => {
    const { store, stop, list, answers, found } = setup();
    store.search(read("refund"));
    await advance(SEARCH_DELAY_MS);
    store.search(read("ledger"));
    await advance(SEARCH_DELAY_MS);

    answers[1]!({ sessions: [session("ledger")], nextCursor: null });
    answers[0]!({ sessions: [session("refund")], nextCursor: null });
    await advance(0);
    expect(found()).toEqual(["ledger"]);

    // The rows of the former profile leave at once. "All profiles" names none.
    store.search(read("ledger", null));
    expect(found()).toEqual([]);
    await advance(SEARCH_DELAY_MS);
    expect(list.mock.calls.at(-1)![1]).toMatchObject({ profile: undefined });
    answers[2]!({ sessions: [session("design")], nextCursor: null });
    await advance(0);
    expect(found()).toEqual(["design"]);

    store.search([]);
    expect(found()).toEqual([]);
    stop();
  });

  it("Should add the next page and keep the cursor of a page that failed", async () => {
    const { store, stop, list, answers, found } = setup();
    store.search(read("refund"));
    await advance(SEARCH_DELAY_MS);
    answers[0]!({ sessions: [session("first")], nextCursor: "page_2" });
    await advance(0);

    list.mockRejectedValueOnce(new Error("lost"));
    await store.loadMore();
    expect(found()).toEqual(["first"]);

    const more = store.loadMore();
    expect(list.mock.calls.at(-1)![1]?.cursor).toBe("page_2");
    answers[1]!({ sessions: [session("second")], nextCursor: null });
    await more;
    expect(found()).toEqual(["first", "second"]);
    stop();
  });
});

describe("withMatches", () => {
  const loaded: ComputerSessions = {
    computer: fixtureComputersByStatus.online,
    sessions: [session("loaded", "Live name")],
    live: true,
    nextCursor: "page_2",
  };
  const matches = new Map([
    [
      "cmp_studio",
      {
        sessions: [session("loaded", "Old name"), session("found"), session("found")],
        ancestors: [],
        nextCursor: null,
      },
    ],
  ]);

  it("Should keep the loaded copy of a session and add each found one once", () => {
    const [entry] = withMatches([loaded], matches);
    expect(entry!.sessions.map(({ name }) => name)).toEqual(["Live name", "found"]);
  });

  it("Should add nothing to a computer that does not answer", () => {
    const offline = { ...loaded, live: false };
    expect(withMatches([offline], matches)).toEqual([offline]);
  });
});
