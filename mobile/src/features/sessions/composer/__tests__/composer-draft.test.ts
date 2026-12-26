import type { PromptAttachmentRef } from "@compozy/client-core";

import { createMemoryStore } from "@/data/key-value-store";

import { previousDraftAction } from "../../new-session/start-attempt";
import { canSendDraft, ComposerStore, draftPrompt, type ComposerDraft } from "../composer-store";
import { createDraftStorage } from "../draft-storage";

const SESSION = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_replay" };

function setup(storage = createMemoryStore(), session = SESSION) {
  let id = 0;
  const discarded: string[] = [];
  const composer = new ComposerStore({
    prepare: () => Promise.reject(new Error("no image")),
    upload: () => Promise.reject(new Error("no image")),
    discard: uri => discarded.push(uri),
    createId: () => `img_${++id}`,
    drafts: createDraftStorage(storage, session),
  });
  return { composer, storage, discarded };
}

describe("composer draft", () => {
  it("Should let the user choose a destination for text from the previous app", () => {
    const { composer, storage } = setup();
    storage.set("new-session.draft", "Check the refunds");
    const restore = previousDraftAction(storage, composer);
    expect(composer.getSnapshot().text).toBe("");
    composer.setText("Keep this");
    restore?.();
    expect(composer.getSnapshot().text).toBe("Keep this");

    const other = { ...SESSION, sessionId: "ses_other" };
    const next = setup(storage, other).composer;
    previousDraftAction(storage, next)?.();
    expect(setup(storage, other).composer.getSnapshot().text).toBe("Check the refunds");
    expect(storage.getString("new-session.draft")).toBeUndefined();
    expect(setup(storage).composer.getSnapshot().text).toBe("Keep this");
  });

  it("Should keep the text of each session until it is sent", () => {
    const { composer, storage } = setup();
    composer.setText("Check the refunds");
    const other = { ...SESSION, sessionId: "ses_other" };
    expect(setup(storage).composer.getSnapshot().text).toBe("Check the refunds");
    expect(setup(storage, other).composer.getSnapshot().text).toBe("");

    composer.take();
    expect(setup(storage).composer.getSnapshot().text).toBe("");
  });

  it("Should not write a quote of the transcript to the disk", () => {
    const { composer, storage } = setup();
    const write = jest.spyOn(storage, "set");
    composer.setQuote("The ledger adds first.");
    expect(write).not.toHaveBeenCalled();
  });

  it("Should send a quote without text and clear it", () => {
    const { composer } = setup();
    expect(canSendDraft(composer.getSnapshot())).toBe(false);
    composer.setQuote("The ledger adds first.");
    expect(canSendDraft(composer.getSnapshot())).toBe(true);
    expect(composer.take()).toMatchObject({ text: "", quote: "The ledger adds first." });
    expect(composer.getSnapshot().quote).toBeNull();
  });

  it.each([
    ["Why?", "> One\n>\n> Two\n\nWhy?"],
    ["", "> One\n>\n> Two"],
    // An agent reads a command only at the start of the message.
    ["/review this", "/review this\n\n> One\n>\n> Two"],
  ])("Should join the quote and the text %j", (text, prompt) => {
    expect(draftPrompt({ text, quote: "One\n\nTwo" })).toBe(prompt);
  });

  it("Should keep the draft behind the edit of a queued message", () => {
    const { composer, storage } = setup();
    composer.setText("The next message");
    composer.startEdit("input_1", "The queued message");
    composer.setText("The queued message, changed");
    expect(canSendDraft(composer.getSnapshot())).toBe(true);
    // The edit saves through its own route, so "Send" never takes it as a new prompt.
    expect(composer.take()).toBeNull();
    expect(setup(storage).composer.getSnapshot().text).toBe("The next message");

    composer.endEdit();
    expect(composer.getSnapshot()).toMatchObject({ text: "The next message", editing: null });

    composer.startEdit("input_1", "The queued message");
    composer.releaseEdit();
    expect(composer.take()?.text).toBe("The next message\n\nThe queued message");
  });

  it("Should take a refused draft back with its images, and never replace a newer one", () => {
    const { composer, discarded } = setup();
    const draft: ComposerDraft = {
      text: "Look at this",
      quote: null,
      attachments: [{ id: "att_1" } as PromptAttachmentRef],
      imageUris: ["file:///cache/one.jpg"],
    };
    expect(composer.restore(draft)).toBe(true);
    expect(composer.restore({ ...draft, text: "Older" })).toBe(false);
    expect(canSendDraft(composer.getSnapshot())).toBe(true);
    expect(composer.take()).toEqual(draft);
    expect(discarded).toEqual([]);
  });

  it("Should put a refused draft of an earlier visit before the text in the field", () => {
    const { composer, storage } = setup();
    composer.setText("The next message");
    composer.rejoin({
      text: "Look at this",
      quote: "The ledger adds first.",
      attachments: [{ id: "att_1" } as PromptAttachmentRef],
      imageUris: ["file:///cache/one.jpg"],
    });
    expect(setup(storage).composer.getSnapshot().text).toBe("Look at this\n\nThe next message");
    expect(composer.take()).toEqual({
      text: "Look at this\n\nThe next message",
      quote: "The ledger adds first.",
      attachments: [{ id: "att_1" }],
      imageUris: ["file:///cache/one.jpg"],
    });
  });
});
