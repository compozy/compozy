// Suite: what a provider limit shows in a session (UT-030, UT-042)
// Invariant: a session without quota says in words what happens next and when, in the operator's
// language, and offers only the actions that its state has. An unknown time is never guessed.
// Boundary IN: the notice for each state of the daemon's quota wait, and the mark and the chip of a
// reserve model.
// Boundary OUT: the window that places it and the cancel request (session-window-content suite).
import type { AgentEventPayload } from "@compozy/client-core";
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { modelCatalogKeys } from "@/systems/model-catalog";
import { providerKeys } from "@/systems/providers";

import type { SessionLimitFallback } from "../../lib/limit-fallback";
import type { SessionQuotaWait } from "../../lib/session-quota-wait";
import { RuntimeActivityNotice } from "../runtime-activity-notice";
import { SessionLimitFallbackChip } from "../session-limit-fallback-chip";
import { SessionQuotaWaitNotice } from "../session-quota-wait-notice";

const NOW = Date.parse("2026-12-30T14:00:00Z");
const MINUTE = 60_000;
const until = (minutes: number) => new Date(NOW + minutes * MINUTE).toISOString();

function quotaWait(overrides: Partial<SessionQuotaWait> = {}): SessionQuotaWait {
  return {
    provider: "codex",
    since: new Date(NOW - 5 * MINUTE).toISOString(),
    until: until(41),
    attempt: 1,
    state: "waiting",
    message_waiting: false,
    ...overrides,
  };
}

function notice(
  wait: SessionQuotaWait,
  props: Partial<Parameters<typeof SessionQuotaWaitNotice>[0]> = {},
  locale: "en" | "pt-BR" = "en"
) {
  return (
    <LocaleProvider locale={locale}>
      <SessionQuotaWaitNotice
        accounts={{ provider: "Codex", count: 3 }}
        onCancel={vi.fn()}
        onContinueWithAgent={vi.fn()}
        wait={wait}
        {...props}
      />
    </LocaleProvider>
  );
}

const title = () => screen.getByTestId("session-quota-wait-title");
const text = () => screen.getByTestId("session-quota-wait-text");
const buttons = () => screen.queryAllByRole("button").map(button => button.textContent);

const CONTINUE = "Continue with another agent…";
const CANCEL = "Don't continue";

describe("SessionQuotaWaitNotice (UT-030)", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
    vi.setSystemTime(NOW);
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it.each([
    [
      "a known time",
      quotaWait(),
      "Waiting for quota",
      "All 3 Codex accounts reached their limit. This session continues by itself when one returns, in about 41 minutes.",
      [CONTINUE, CANCEL],
    ],
    [
      "an unknown time",
      quotaWait({ until: undefined }),
      "Waiting for quota",
      "All 3 Codex accounts reached their limit. This session continues by itself when one returns. No return time yet.",
      [CONTINUE, CANCEL],
    ],
    [
      "a message that waits",
      quotaWait({ message_waiting: true }),
      "Waiting for quota",
      "Your message runs when an account returns, in about 41 minutes.",
      [CONTINUE, CANCEL],
    ],
    [
      "a message that waits without a time",
      quotaWait({ message_waiting: true, until: undefined }),
      "Waiting for quota",
      "Your message runs when an account returns. No return time yet.",
      [CONTINUE, CANCEL],
    ],
    [
      "automatic resume off",
      quotaWait({ state: "resume_off", attempt: 0 }),
      "Automatic resume is off",
      "All 3 Codex accounts reached their limit. An account returns in about 41 minutes. Send a message then to continue.",
      [CONTINUE],
    ],
    [
      "automatic resume off and a message that the daemon keeps",
      quotaWait({ state: "resume_off", message_waiting: true }),
      "Automatic resume is off",
      "All 3 Codex accounts reached their limit. An account returns in about 41 minutes. Send a message then to continue. Your waiting message runs before it.",
      [CONTINUE, CANCEL],
    ],
    [
      "a session that continues",
      quotaWait({ state: "continuing" }),
      "Continuing",
      "Quota returned. This session continues now.",
      [],
    ],
    [
      "attempts that ended",
      quotaWait({ state: "attempts_ended" }),
      "Automatic resume stopped",
      "Codex did not continue after several attempts. Send a message to try again.",
      [CONTINUE, CANCEL],
    ],
  ])("Should say what happens next with %s", (_state, wait, heading, words, actions) => {
    render(notice(wait));
    expect(screen.getByRole("group", { name: heading })).toBe(
      screen.getByTestId("session-quota-wait")
    );
    expect(title()).toHaveTextContent(heading);
    expect(text()).toHaveTextContent(words);
    expect(buttons()).toEqual(actions);
    // A wait is not a failure.
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("Should claim a number of accounts only when each one is at its limit", () => {
    const { rerender } = render(notice(quotaWait(), { accounts: { provider: "Codex", count: 1 } }));
    expect(text()).toHaveTextContent(/^The Codex account reached its limit\./);
    rerender(notice(quotaWait(), { accounts: { provider: "Codex", count: null } }));
    expect(text()).toHaveTextContent(/^No Codex account has quota\./);
  });

  it("Should not show the provider ID while no source gives its name", () => {
    const accounts = { provider: null, count: null };
    const { rerender } = render(notice(quotaWait(), { accounts }));
    expect(text()).toHaveTextContent(/^No account has quota\. This session continues/);
    const ended = quotaWait({ state: "attempts_ended" });
    rerender(notice(ended, { accounts }));
    expect(text()).toHaveTextContent(/^The provider did not continue after several attempts\./);
    rerender(notice(ended, { accounts }, "pt-BR"));
    expect(text()).toHaveTextContent(/^O provedor não continuou após várias tentativas\./);
  });

  it("Should count down without an announcement and stop at the return time", () => {
    render(notice(quotaWait({ until: until(112) })));
    expect(text()).toHaveTextContent("in about 1 hour and 52 minutes.");
    expect(title()).toHaveAttribute("aria-live", "polite");
    expect(text().closest("[aria-live]")).toBeNull();
    act(() => {
      vi.advanceTimersByTime(111 * MINUTE);
    });
    expect(text()).toHaveTextContent("in about 1 minute.");
    act(() => {
      vi.advanceTimersByTime(MINUTE);
    });
    expect(text()).toHaveTextContent("This session continues by itself in a moment.");
  });

  it("Should run both actions, and hold Don't continue while the request is on the wire", async () => {
    vi.useRealTimers();
    const user = userEvent.setup();
    const onCancel = vi.fn();
    const onContinueWithAgent = vi.fn();
    const props = { onCancel, onContinueWithAgent };
    const { rerender } = render(notice(quotaWait(), props));
    await user.click(screen.getByRole("button", { name: CONTINUE }));
    await user.click(screen.getByRole("button", { name: CANCEL }));
    expect(onContinueWithAgent).toHaveBeenCalledTimes(1);
    expect(onCancel).toHaveBeenCalledTimes(1);
    rerender(notice(quotaWait(), { ...props, isCanceling: true }));
    expect(screen.getByRole("button", { name: CANCEL })).toBeDisabled();
    expect(screen.getByRole("button", { name: CANCEL })).toHaveAttribute("aria-busy", "true");
    // A reader who cannot act on the session gets the words alone.
    rerender(notice(quotaWait(), { onCancel: undefined, onContinueWithAgent: undefined }));
    expect(buttons()).toEqual([]);
  });

  it("Should change its language in place", () => {
    const { rerender } = render(notice(quotaWait({ until: until(112) })));
    const mounted = screen.getByTestId("session-quota-wait");
    rerender(notice(quotaWait({ until: until(112) }), {}, "pt-BR"));
    expect(screen.getByRole("group", { name: "Aguardando cota" })).toBe(mounted);
    expect(text()).toHaveTextContent(
      "Todas as 3 contas Codex atingiram o limite. Esta sessão continua sozinha quando uma conta voltar, em cerca de 1 hora e 52 minutos."
    );
    expect(buttons()).toEqual(["Continuar com outro agente…", "Não continuar"]);
    rerender(notice(quotaWait({ until: until(112) })));
    expect(text()).toHaveTextContent("in about 1 hour and 52 minutes.");
  });
});

describe("A reserve model at a provider limit (UT-042)", () => {
  // Local times, so each word is the same in every zone.
  const AT = new Date(2027, 0, 1, 14, 0).getTime();
  const local = (day: number, hour: number) => new Date(2027, 0, day, hour, 0).toISOString();
  const CLAUDE = { provider: "claude", model: "claude-opus-5-5" };
  const GPT = { provider: "codex", model: "gpt-6" };

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
    vi.setSystemTime(AT);
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  function catalog() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(providerKeys.forComputer("local").lists(), {
      providers: [
        { name: "claude", display_name: "Claude" },
        { name: "codex", display_name: "Codex" },
      ],
    });
    client.setQueryData(
      modelCatalogKeys.forComputer("local").allModels("all", undefined, undefined, true),
      {
        models: [
          { provider_id: "claude", model_id: "claude-opus-5-5", display_name: "Opus 5.5" },
          { provider_id: "claude", model_id: "claude-sonnet-5-5", display_name: "Sonnet 5.5" },
          { provider_id: "codex", model_id: "gpt-6", display_name: "GPT" },
        ],
      }
    );
    return client;
  }

  function show(ui: ReactNode, locale: "en" | "pt-BR" = "en") {
    const client = catalog();
    const tree = (language: "en" | "pt-BR") => (
      <QueryClientProvider client={client}>
        <LocaleProvider locale={language}>{ui}</LocaleProvider>
      </QueryClientProvider>
    );
    const view = render(tree(locale));
    return { ...view, speak: (language: "en" | "pt-BR") => view.rerender(tree(language)) };
  }

  const change = (from: typeof CLAUDE, to: typeof CLAUDE, evidence: Record<string, unknown>) =>
    ({
      type: "transcript_marker.created",
      marker: {
        kind: "transcript_marker.runtime_changed",
        summary: "Daemon words",
        occurred_at: local(1, 14),
        evidence: {
          provider: to.provider,
          model: to.model,
          from_provider: from.provider,
          from_model: from.model,
          at: local(1, 14),
          ...evidence,
        },
      },
    }) satisfies AgentEventPayload;
  const line = () => screen.getByTestId("transcript-marker-notice");

  it.each([
    [
      "a time today",
      GPT,
      local(1, 18),
      "Claude reached its limit until 18:00. This conversation continues on GPT.",
    ],
    [
      "a time on another day",
      GPT,
      local(3, 9),
      "Claude reached its limit until Jan 3, 09:00. This conversation continues on GPT.",
    ],
    [
      "no time",
      GPT,
      undefined,
      "Claude reached its limit, with no return time yet. This conversation continues on GPT.",
    ],
    [
      "two models of one provider",
      { provider: "claude", model: "claude-sonnet-5-5" },
      local(1, 18),
      "Opus 5.5 reached its limit until 18:00. This conversation continues on Sonnet 5.5.",
    ],
  ])("Should mark the change of model with %s", (_case, to, back, words) => {
    show(
      <RuntimeActivityNotice
        event={change(CLAUDE, to, { reason: "provider_limit", ...(back ? { until: back } : {}) })}
      />
    );
    expect(line()).toHaveTextContent(words);
    expect(line()).toHaveAttribute("data-tone", "neutral");
  });

  it("Should mark the return, and leave the person's own change to the usual line", () => {
    const { unmount } = show(
      <RuntimeActivityNotice event={change(GPT, CLAUDE, { reason: "provider_limit_return" })} />
    );
    expect(line()).toHaveTextContent(/^This conversation is back on Opus 5\.5\.$/);
    unmount();
    show(<RuntimeActivityNotice event={change(CLAUDE, GPT, {})} />);
    expect(line()).not.toHaveAttribute("data-quota-marker");
  });

  function chip(
    overrides: Partial<SessionLimitFallback> = {},
    props: Partial<Parameters<typeof SessionLimitFallbackChip>[0]> = {}
  ) {
    return (
      <SessionLimitFallbackChip
        disabled={false}
        fallback={{
          from: CLAUDE,
          to: GPT,
          reason: "provider_limit",
          until: local(1, 18),
          ...overrides,
        }}
        isSaving={false}
        onChoose={vi.fn()}
        runtime={{
          status: "ready",
          selection_revision: 4,
          requested: { ...CLAUDE, reasoning_effort: "high", speed: "fast" },
          effective: { ...GPT, reasoning_effort: "medium", speed: "normal" },
        }}
        {...props}
      />
    );
  }
  const trigger = () => screen.getByTestId("session-limit-fallback");

  it.each([
    ["the time", local(1, 18), "GPT until 18:00", "GPT até 18:00"],
    ["no time", undefined, "GPT for now", "GPT por enquanto"],
    [
      "a time that passed",
      local(1, 13),
      "GPT until your next message",
      "GPT até sua próxima mensagem",
    ],
  ])("Should name the reserve model in the composer with %s", (_case, back, en, pt) => {
    const { speak } = show(chip({ until: back }));
    expect(trigger()).toHaveAccessibleName(en);
    speak("pt-BR");
    expect(trigger()).toHaveAccessibleName(pt);
  });

  it.each([
    ["Go back now", [{ ...CLAUDE, reasoning_effort: "high" }, "fast"]],
    ["Stay on this model", [{ ...GPT, reasoning_effort: "medium" }, "normal"]],
  ])("Should save the person's choice with %s", async (action, choice) => {
    vi.useRealTimers();
    const user = userEvent.setup();
    const onChoose = vi.fn();
    // No time, so the words do not depend on the real clock of this test.
    show(chip({ until: undefined }, { onChoose }));
    await user.click(trigger());
    await user.click(await screen.findByRole("menuitem", { name: action }));
    expect(onChoose).toHaveBeenCalledExactlyOnceWith(...choice);
  });

  it("Should hold the chip while the choice saves", () => {
    show(chip({}, { isSaving: true }));
    expect(trigger()).toBeDisabled();
    expect(trigger()).toHaveAttribute("aria-busy", "true");
  });

  it.each([
    [
      "a time",
      { next_selection_at: local(1, 18) },
      "All your models are at their limit. Work continues at 18:00.",
    ],
    [
      "a message that waits",
      { next_selection_at: local(1, 18), message_waiting: true },
      "All your models are at their limit. Your message runs at 18:00.",
    ],
    // The return of one account is not the time of the work, so it is not a substitute.
    [
      "no time",
      { next_selection_at: undefined, until: local(1, 16) },
      "All your models are at their limit. Work continues when a model returns. No return time yet.",
    ],
  ])("Should say that each model is at its limit with %s", (_case, overrides, words) => {
    render(notice(quotaWait({ all_limited: true, ...overrides }), { onAddReserveModel: vi.fn() }));
    expect(text()).toHaveTextContent(words);
    // The list exists, so the notice does not ask for one.
    expect(buttons()).toEqual([CONTINUE, CANCEL]);
  });

  it("Should offer a reserve model while the wait has no list", async () => {
    vi.useRealTimers();
    const onAddReserveModel = vi.fn();
    render(notice(quotaWait(), { onAddReserveModel }));
    await userEvent.setup().click(screen.getByRole("button", { name: "Add a reserve model" }));
    expect(onAddReserveModel).toHaveBeenCalledOnce();
  });
});
