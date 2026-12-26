import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { buildTerminalQuote } from "@/systems/terminal/parts";

import { getFirstPromptSendFailed, sendFirstPrompt } from "../../lib/session-first-prompt";
import {
  clearSessionTerminalQuote,
  peekSessionTerminalQuote,
} from "../../lib/session-terminal-quote";
import { DRAFT_KEY_PREFIX, SESSION_DRAFTS_STORAGE_KEY } from "../session-draft-storage";
import { sessionStore } from "../session-store";

function storedDrafts(): Record<string, string | null> {
  return Object.fromEntries(
    Object.keys(window.localStorage)
      .filter(key => key.startsWith(DRAFT_KEY_PREFIX))
      .map(key => [key.slice(DRAFT_KEY_PREFIX.length), window.localStorage.getItem(key)])
  );
}

const { mockNotifyUser } = vi.hoisted(() => ({ mockNotifyUser: vi.fn() }));

vi.mock("@/lib/user-feedback", () => ({ notifyUser: mockNotifyUser }));

// Suite: session store transitions
// Invariant: Only validated non-empty drafts survive browser rehydration; session-scoped operations
// never affect another session; Goal feedback remains coherent; and a first prompt typed before its
// session existed is delivered at most once and never persisted or destroyed by a refusal.
// Typing reaches storage once per pause, and a hide or a discard writes at once, so a normal exit
// loses no text and a sent draft never returns; two windows never overwrite each other's drafts, and
// text that one window typed after the draft that the other one sent stays.
// Boundary IN: Session-local drafts, first-prompt handoff (store transitions + `sendFirstPrompt`),
// and Goal feedback transitions.
// Boundary OUT: React subscriptions and prompt transport, owned by their consumer suites.
describe("session store", () => {
  beforeEach(() => {
    window.localStorage.clear();
    sessionStore.trigger.allDraftsDiscarded();
  });

  afterEach(() => {
    sessionStore.trigger.sessionInteractionRemoved({ sessionId: "session-persisted" });
    sessionStore.trigger.sessionInteractionRemoved({ sessionId: "session-transient" });
  });

  it("Should persist and rehydrate only non-empty session drafts", () => {
    sessionStore.trigger.composerDraftChanged({
      sessionId: "session-persisted",
      text: "Revisão 😊 antes   do lançamento",
    });
    sessionStore.trigger.firstPromptQueued({
      sessionId: "session-transient",
      text: "Do not persist this handoff",
    });
    sessionStore.trigger.goalCommandReported({
      sessionId: "session-transient",
      result: {
        outcome: "error",
        reason_code: "goal_agent_refused",
        replaced_run_id: null,
        snapshot: null,
      },
    });

    window.dispatchEvent(new Event("pagehide"));
    expect(storedDrafts()).toEqual({ "session-persisted": "Revisão 😊 antes   do lançamento" });
    expect(window.localStorage.getItem(SESSION_DRAFTS_STORAGE_KEY)).toBeNull();

    sessionStore.trigger.allDraftsDiscarded();
    const storedValue = JSON.stringify({
      drafts: {
        "session-persisted": "Revisão 😊 antes   do lançamento",
        blank: "",
        invalid: 42,
        // The retired shared empty-desktop slot never resurfaces in any project.
        "desktop:new-session": "Prompt typed before drafts were kept per project",
      },
      firstPrompts: { unsafe: { text: "must not hydrate", claimed: false } },
      goalFeedback: { unsafe: { errorVisible: true } },
      version: 1,
    });
    window.localStorage.setItem(SESSION_DRAFTS_STORAGE_KEY, storedValue);
    window.dispatchEvent(
      new StorageEvent("storage", {
        key: SESSION_DRAFTS_STORAGE_KEY,
        newValue: storedValue,
      })
    );

    expect(sessionStore.getSnapshot().context.drafts).toEqual({
      "session-persisted": "Revisão 😊 antes   do lançamento",
    });
    expect(storedDrafts()).toEqual({ "session-persisted": "Revisão 😊 antes   do lançamento" });
    expect(window.localStorage.getItem(SESSION_DRAFTS_STORAGE_KEY)).toBeNull();
    expect(sessionStore.getSnapshot().context.firstPrompts.unsafe).toBeUndefined();
    expect(sessionStore.getSnapshot().context.goalFeedback.unsafe).toBeUndefined();
  });

  describe("draft writes", () => {
    const type = (sessionId: string, text: string) =>
      sessionStore.trigger.composerDraftChanged({ sessionId, text });
    // Change the other window's slots before delivery of the first storage event.
    const storeFromAnotherWindow = (drafts: Record<string, string>) => {
      const keys = new Set([...Object.keys(storedDrafts()), ...Object.keys(drafts)]);
      for (const id of keys) {
        const key = DRAFT_KEY_PREFIX + id;
        if (drafts[id]) window.localStorage.setItem(key, drafts[id]);
        else window.localStorage.removeItem(key);
      }
      const key = DRAFT_KEY_PREFIX + [...keys][0];
      return () => window.dispatchEvent(new StorageEvent("storage", { key }));
    };
    const writeFromAnotherWindow = (drafts: Record<string, string>) =>
      storeFromAnotherWindow(drafts)();

    beforeEach(() => {
      vi.useFakeTimers();
    });

    afterEach(() => {
      sessionStore.trigger.allDraftsDiscarded();
      vi.restoreAllMocks();
      vi.useRealTimers();
    });

    it("Should leave storage alone during a burst of typing and write after the pause", () => {
      for (const text of ["f", "fi", "fix", "fix ", "fix it"]) {
        type("session-a", text);
        vi.advanceTimersByTime(100);
        expect(storedDrafts()).toEqual({});
      }

      vi.advanceTimersByTime(300);
      expect(storedDrafts()).toEqual({ "session-a": "fix it" });
    });

    it("Should write within two seconds while typing never pauses", () => {
      for (let step = 1; step <= 10; step += 1) {
        type("session-a", `text ${step}`);
        vi.advanceTimersByTime(200);
      }
      expect(storedDrafts()).toEqual({ "session-a": "text 10" });

      // The next burst gets its own limit.
      type("session-a", "text 11");
      vi.advanceTimersByTime(200);
      expect(storedDrafts()).toEqual({ "session-a": "text 10" });
    });

    it.each([
      { exit: "a page hide", leave: () => window.dispatchEvent(new Event("pagehide")) },
      {
        exit: "a hidden document",
        leave: () => {
          vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
          document.dispatchEvent(new Event("visibilitychange"));
        },
      },
    ])("Should write waiting text at once on $exit", ({ leave }) => {
      type("session-a", "unsent words");
      leave();
      expect(storedDrafts()).toEqual({ "session-a": "unsent words" });
    });

    it("Should remove a discarded draft from storage at once and keep other waiting text", () => {
      type("session-a", "sent message");
      vi.advanceTimersByTime(300);
      type("session-b", "still typing");
      sessionStore.trigger.composerDraftDiscarded({ sessionId: "session-a" });
      expect(storedDrafts()).toEqual({ "session-b": "still typing" });
    });

    it("Should keep newer local text over another window's write and still take its other drafts", () => {
      type("session-a", "old text");
      vi.advanceTimersByTime(300);
      type("session-a", "newer text");
      writeFromAnotherWindow({ "session-a": "old text", "session-b": "from the other window" });

      const merged = { "session-a": "newer text", "session-b": "from the other window" };
      expect(sessionStore.getSnapshot().context.drafts).toEqual(merged);
      vi.advanceTimersByTime(300);
      expect(storedDrafts()).toEqual(merged);

      // Nothing waits here any more, so the other window's next write wins.
      writeFromAnotherWindow({ "session-b": "from the other window" });
      expect(sessionStore.getSnapshot().context.drafts).toEqual({
        "session-b": "from the other window",
      });
    });

    it("Should keep concurrent writes to different sessions even when a window sees stale storage", () => {
      type("session-a", "written here");
      const deliver = storeFromAnotherWindow({ "session-b": "written there" });
      const read = vi.spyOn(Storage.prototype, "key").mockReturnValue(null);
      vi.advanceTimersByTime(300);
      read.mockRestore();
      const both = { "session-a": "written here", "session-b": "written there" };
      expect(storedDrafts()).toEqual(both);
      deliver();
      expect(sessionStore.getSnapshot().context.drafts).toEqual(both);
    });

    it("Should preserve newer drafts and resume an interrupted migration without losing other sessions", () => {
      const legacy = JSON.stringify({ version: 1, drafts: { a: "older", b: "recover me" } });
      window.localStorage.setItem(SESSION_DRAFTS_STORAGE_KEY, legacy);
      window.localStorage.setItem(DRAFT_KEY_PREFIX + "a", "newer");
      const write = vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => {
        throw new DOMException("Full", "QuotaExceededError");
      });
      const error = vi.spyOn(console, "error").mockImplementation(() => {});
      window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }));
      expect(window.localStorage.getItem(SESSION_DRAFTS_STORAGE_KEY)).toBe(legacy);
      expect(sessionStore.getSnapshot().context.drafts).toEqual({ a: "newer", b: "recover me" });
      expect(error).toHaveBeenCalledOnce();
      write.mockRestore();
      window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }));
      expect(window.localStorage.getItem(SESSION_DRAFTS_STORAGE_KEY)).toBeNull();
      expect(storedDrafts()).toEqual({ a: "newer", b: "recover me" });
    });

    it("Should write only its own changes over a value whose storage event has not arrived", () => {
      type("session-a", "sent message");
      type("session-b", "old text");
      vi.advanceTimersByTime(300);
      type("session-c", "typed here");
      storeFromAnotherWindow({ "session-a": "sent message", "session-b": "typed there" });

      sessionStore.trigger.composerDraftDiscarded({ sessionId: "session-a" });
      expect(storedDrafts()).toEqual({ "session-b": "typed there", "session-c": "typed here" });
    });

    it.each([
      { order: "after its event", remove: () => writeFromAnotherWindow({}) },
      {
        order: "when a write runs before its event",
        remove: () => {
          const deliver = storeFromAnotherWindow({});
          window.dispatchEvent(new Event("pagehide"));
          expect(storedDrafts()).toEqual({
            "session-a": "message, edited",
            "session-b": "new only here",
          });
          deliver();
        },
      },
      {
        order: "when it cleared the storage",
        remove: () => {
          window.localStorage.clear();
          window.dispatchEvent(new StorageEvent("storage", { key: null }));
        },
      },
    ])(
      "Should keep text that another window never saw when it removes the draft, $order",
      ({ remove }) => {
        type("session-a", "message");
        vi.advanceTimersByTime(300);
        type("session-a", "message, edited");
        type("session-b", "new only here");
        remove();

        const kept = { "session-a": "message, edited", "session-b": "new only here" };
        expect(sessionStore.getSnapshot().context.drafts).toEqual(kept);
        vi.advanceTimersByTime(300);
        expect(storedDrafts()).toEqual(kept);
      }
    );

    it("Should not bring back a draft that another window sent", () => {
      type("session-a", "message");
      vi.advanceTimersByTime(300);
      // Typed and deleted again: the waiting text is the text that the other window sends.
      type("session-a", "message!");
      type("session-a", "message");
      writeFromAnotherWindow({});

      expect(sessionStore.getSnapshot().context.drafts).toEqual({});
      vi.advanceTimersByTime(2_000);
      expect(storedDrafts()).toEqual({});
    });

    it("Should take the drafts of another window when Back or Forward restores the page", () => {
      type("session-a", "old text");
      window.dispatchEvent(new Event("pagehide"));
      // The page is away, so no storage event arrives.
      storeFromAnotherWindow({ "session-a": "newer text" });
      window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }));
      expect(sessionStore.getSnapshot().context.drafts).toEqual({ "session-a": "newer text" });
    });

    it("Should keep a draft written here after the change that a late event reports", () => {
      const deliver = storeFromAnotherWindow({ "session-b": "from the other window" });
      type("session-a", "written here");
      vi.advanceTimersByTime(300);
      deliver();
      expect(sessionStore.getSnapshot().context.drafts).toEqual({
        "session-a": "written here",
        "session-b": "from the other window",
      });
    });

    it("Should keep every draft of this window when the stored value is unreadable", () => {
      type("session-a", "already written");
      vi.advanceTimersByTime(300);
      type("session-b", "waiting");
      const newValue = JSON.stringify({ drafts: null, version: 1 });
      window.localStorage.setItem(SESSION_DRAFTS_STORAGE_KEY, newValue);
      window.dispatchEvent(
        new StorageEvent("storage", { key: SESSION_DRAFTS_STORAGE_KEY, newValue })
      );

      const kept = { "session-a": "already written", "session-b": "waiting" };
      expect(sessionStore.getSnapshot().context.drafts).toEqual(kept);
      vi.advanceTimersByTime(300);
      expect(storedDrafts()).toEqual(kept);
    });

    it("Should remove accepted text from storage at once and keep what follows it", () => {
      type("session-a", "sent text");
      vi.advanceTimersByTime(300);
      type("session-a", "sent text and more");
      sessionStore.trigger.composerSubmissionAccepted({
        sessionId: "session-a",
        remainder: " and more",
      });
      expect(storedDrafts()).toEqual({ "session-a": " and more" });
    });
  });

  it("removes an empty composer draft and reports discard availability", () => {
    const initial = sessionStore.getInitialSnapshot();

    expect(sessionStore.can.composerDraftDiscarded({ sessionId: "session-a" })).toBe(false);
    sessionStore.trigger.composerDraftChanged({ sessionId: "session-a", text: "Hello" });
    expect(sessionStore.can.composerDraftDiscarded({ sessionId: "session-a" })).toBe(true);
    sessionStore.trigger.composerDraftDiscarded({ sessionId: "session-a" });

    const [withDraft] = sessionStore.transition(initial, {
      type: "composerDraftChanged",
      sessionId: "session-a",
      text: "Hello",
    });
    const [withoutDraft] = sessionStore.transition(withDraft, {
      type: "composerDraftChanged",
      sessionId: "session-a",
      text: "",
    });

    expect(withoutDraft.context.drafts["session-a"]).toBeUndefined();
    expect(sessionStore.can.composerDraftDiscarded({ sessionId: "session-a" })).toBe(false);
  });

  it("removes one session interaction without touching another session", () => {
    const [withFirstDraft] = sessionStore.transition(sessionStore.getInitialSnapshot(), {
      type: "composerDraftChanged",
      sessionId: "session-a",
      text: "Alpha draft",
    });
    const [withBothDrafts] = sessionStore.transition(withFirstDraft, {
      type: "composerDraftChanged",
      sessionId: "session-b",
      text: "Bravo draft",
    });
    const [withFirstFeedback] = sessionStore.transition(withBothDrafts, {
      type: "goalCommandReported",
      sessionId: "session-a",
      command: "/goal alpha",
      result: { outcome: "status", reason_code: null, replaced_run_id: null, snapshot: null },
    });
    const [withBothFeedback] = sessionStore.transition(withFirstFeedback, {
      type: "goalCommandReported",
      sessionId: "session-b",
      command: "/goal bravo",
      result: { outcome: "status", reason_code: null, replaced_run_id: null, snapshot: null },
    });
    const [withFirstPrompts] = sessionStore.transition(withBothFeedback, {
      type: "firstPromptQueued",
      sessionId: "session-a",
      text: "Alpha first message",
    });
    const [withBothPrompts] = sessionStore.transition(withFirstPrompts, {
      type: "firstPromptQueued",
      sessionId: "session-b",
      text: "Bravo first message",
    });
    const [snapshot] = sessionStore.transition(withBothPrompts, {
      type: "sessionInteractionRemoved",
      sessionId: "session-a",
    });

    expect(snapshot.context.drafts["session-a"]).toBeUndefined();
    expect(snapshot.context.goalFeedback["session-a"]).toBeUndefined();
    expect(snapshot.context.firstPrompts["session-a"]).toBeUndefined();
    expect(snapshot.context.drafts["session-b"]).toBe("Bravo draft");
    expect(snapshot.context.goalFeedback["session-b"]?.command).toBe("/goal bravo");
    expect(snapshot.context.firstPrompts["session-b"]?.text).toBe("Bravo first message");
  });

  it("records Goal feedback atomically and acknowledges only visible errors", () => {
    const [reported] = sessionStore.transition(sessionStore.getInitialSnapshot(), {
      type: "goalCommandReported",
      sessionId: "session-a",
      command: "/goal replace run_1 Rewrite the plan",
      result: {
        outcome: "error",
        reason_code: "goal_replace_stale",
        replaced_run_id: null,
        snapshot: null,
      },
    });
    const [acknowledged] = sessionStore.transition(reported, {
      type: "goalErrorAcknowledged",
      sessionId: "session-a",
    });

    expect(reported.context.goalFeedback["session-a"]).toMatchObject({
      command: "/goal replace run_1 Rewrite the plan",
      errorVisible: true,
      result: { outcome: "error", reason_code: "goal_replace_stale" },
    });
    expect(acknowledged.context.goalFeedback["session-a"]?.errorVisible).toBe(false);
    expect(sessionStore.can.goalErrorAcknowledged({ sessionId: "session-a" })).toBe(false);
  });

  // These exercise `sendFirstPrompt` against the live store rather than a pure
  // transition, because the exactly-once guard is the read-then-claim pair
  // itself — a transition test would step over the very thing being verified.
  describe("first prompt handoff", () => {
    const sessionId = "session-first-prompt";

    beforeEach(() => {
      mockNotifyUser.mockReset();
      clearSessionTerminalQuote(sessionId);
      sessionStore.trigger.sessionInteractionRemoved({ sessionId });
    });

    it("Should deliver a queued first prompt once and forget it", () => {
      const send = vi.fn();
      sessionStore.trigger.firstPromptQueued({ sessionId, text: "Investigate the regression" });

      sendFirstPrompt(sessionId, send);
      sendFirstPrompt(sessionId, send);

      expect(send).toHaveBeenCalledTimes(1);
      expect(send).toHaveBeenCalledWith(
        "Investigate the regression",
        expect.objectContaining({ text: "Investigate the regression" })
      );
      expect(sessionStore.getSnapshot().context.firstPrompts[sessionId]).toBeUndefined();
      expect(sessionStore.getSnapshot().context.drafts[sessionId]).toBeUndefined();
    });

    it("Should not send again once the prompt is claimed by an earlier attempt", () => {
      sessionStore.trigger.firstPromptQueued({ sessionId, text: "Only once" });
      sessionStore.trigger.firstPromptClaimed({ sessionId });

      const send = vi.fn();
      sendFirstPrompt(sessionId, send);

      expect(send).not.toHaveBeenCalled();
    });

    it("Should keep a refused first prompt as a composer draft instead of losing it", () => {
      const send = vi.fn(() => {
        throw new Error("composer refused the message");
      });
      sessionStore.trigger.firstPromptQueued({ sessionId, text: "Words worth keeping" });

      sendFirstPrompt(sessionId, send);

      expect(sessionStore.getSnapshot().context.drafts[sessionId]).toBe("Words worth keeping");
      expect(sessionStore.getSnapshot().context.firstPrompts[sessionId]).toBeUndefined();
      expect(mockNotifyUser).toHaveBeenCalledWith({
        message: getFirstPromptSendFailed(),
        tone: "error",
      });
    });

    it("Should do nothing when no first prompt was queued", () => {
      const send = vi.fn();

      sendFirstPrompt(sessionId, send);

      expect(send).not.toHaveBeenCalled();
      expect(mockNotifyUser).not.toHaveBeenCalled();
    });

    it("Should refuse to queue a blank first prompt", () => {
      sessionStore.trigger.firstPromptQueued({ sessionId, text: "   " });

      expect(sessionStore.getSnapshot().context.firstPrompts[sessionId]).toBeUndefined();
    });

    it("Should stage a sourced quote instead of sending the envelope as the first message", () => {
      const quote = buildTerminalQuote({
        terminalId: "term-4f21c9a03b7e",
        fromLine: 12,
        lines: ["FAIL src/api/users.test.ts"],
      });
      const send = vi.fn();
      sessionStore.trigger.firstPromptQueued({ sessionId, text: quote.text });

      sendFirstPrompt(sessionId, send);

      expect(send).not.toHaveBeenCalled();
      expect(peekSessionTerminalQuote(sessionId)?.text).toBe(quote.text);
      expect(sessionStore.getSnapshot().context.firstPrompts[sessionId]).toBeUndefined();
      expect(sessionStore.getSnapshot().context.drafts[sessionId]).toBeUndefined();
      clearSessionTerminalQuote(sessionId);
    });
  });
});
