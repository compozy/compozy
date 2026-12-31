// Suite: SessionQuotaWaitNotice (UT-030)
// Invariant: a session without quota says in words what happens next and when, in the operator's
// language, and offers only the actions that its state has. An unknown time is never guessed.
// Boundary IN: the notice and its words for each state of the daemon's quota wait.
// Boundary OUT: the window that places it and the cancel request (session-window-content suite).
import { LocaleProvider } from "@compozy/i18n/react";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { SessionQuotaWait } from "../../lib/session-quota-wait";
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
