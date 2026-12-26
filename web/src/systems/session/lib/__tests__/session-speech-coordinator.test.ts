import { describe, expect, it, vi } from "vitest";

import { SpeechCoordinator } from "../session-speech-coordinator";
import type {
  SpeechCallbacks,
  SpeechEngine,
  SpeechJob,
  SpeechKey,
  SpeechPreferences,
} from "../session-speech-types";

const key: SpeechKey = {
  ownerId: "pane-1",
  computerId: "local",
  workspaceId: "workspace",
  sessionId: "session",
  messageId: "a",
};

function job(messageId = "a", ownerId = "pane-1"): SpeechJob {
  return {
    key: { ...key, messageId, ownerId },
    segments: [
      { index: 0, text: "First." },
      { index: 1, text: "Second." },
    ],
    preferences: { version: 1, mode: "local", voiceURI: null, language: null, rate: 1 },
  };
}

function fakeEngine() {
  const calls: {
    events: SpeechCallbacks;
    preferences: SpeechPreferences;
    signal: AbortSignal;
    pause: ReturnType<typeof vi.fn>;
    resume: ReturnType<typeof vi.fn>;
    stop: ReturnType<typeof vi.fn>;
  }[] = [];
  const engine: SpeechEngine = {
    startSegment: (_segment, preferences, signal, events) => {
      const handle = { pause: vi.fn(), resume: vi.fn(), stop: vi.fn() };
      calls.push({ events, preferences, signal, ...handle });
      return handle;
    },
  };
  return { engine, calls };
}

describe("shared speech coordinator", () => {
  it("plays segments in order and replays explicitly", async () => {
    const { engine, calls } = fakeEngine();
    const player = new SpeechCoordinator();
    player.start(job(), engine);
    expect(player.store.getSnapshot().context.phase).toBe("loading");
    calls[0]!.events.onStarted();
    expect(player.store.getSnapshot().context.phase).toBe("playing");
    calls[0]!.events.onEnded();
    await Promise.resolve();
    expect(calls).toHaveLength(2);
    calls[1]!.events.onEnded();
    await Promise.resolve();
    expect(player.store.getSnapshot().context.phase).toBe("ended");
    const updated = { ...job().preferences, voiceURI: "new-voice", language: "pt-BR", rate: 1.25 };
    const replay = fakeEngine();
    player.replay(key, updated, replay.engine);
    expect(calls).toHaveLength(2);
    expect(replay.calls).toHaveLength(1);
    expect(calls[0]!.preferences).toEqual(job().preferences);
    expect(calls[1]!.preferences).toEqual(job().preferences);
    expect(replay.calls[0]!.preferences).toEqual(updated);
    expect(player.store.getSnapshot().context.segmentIndex).toBe(0);
    player.dispose();
  });

  it("fences stale callbacks after another pane starts speaking", () => {
    const { engine, calls } = fakeEngine();
    const player = new SpeechCoordinator();
    player.start(job(), engine);
    player.start(job("b", "pane-2"), engine);
    expect(calls[0]!.stop).toHaveBeenCalledOnce();
    expect(calls[0]!.signal.aborted).toBe(true);
    calls[0]!.events.onEnded();
    calls[0]!.events.onError("timeout");
    player.stopScope(key);
    expect(player.store.getSnapshot().context.key?.messageId).toBe("b");
    expect(player.store.getSnapshot().context.phase).toBe("loading");
    player.dispose();
  });

  it("does not advance the queue while paused even if the current segment ends", async () => {
    const { engine, calls } = fakeEngine();
    const player = new SpeechCoordinator();
    player.start(job(), engine);
    player.pause(key);
    calls[0]!.events.onEnded();
    calls[0]!.events.onEnded();
    await Promise.resolve();
    expect(calls).toHaveLength(1);
    expect(player.store.getSnapshot().context.phase).toBe("paused");
    player.resume(key);
    expect(calls).toHaveLength(2);
    player.stop(key);
    expect(calls[1]!.signal.aborted).toBe(true);
    expect(player.store.getSnapshot().context.phase).toBe("idle");
  });

  it("stops on owning scope disposal without stopping a different pane", () => {
    const { engine, calls } = fakeEngine();
    const player = new SpeechCoordinator();
    player.start(job(), engine);
    player.stopScope({ ...key, ownerId: "other" });
    expect(calls[0]!.signal.aborted).toBe(false);
    player.stopScope(key);
    expect(calls[0]!.signal.aborted).toBe(true);
    expect(player.store.getSnapshot().context.key).toBeNull();
  });
});
