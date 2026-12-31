import type { AgentEventPayload, RuntimeActivityPayload } from "@compozy/client-core";
import { LocaleProvider } from "@compozy/i18n/react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { SessionDeriveContext } from "../../contexts/session-derive-context-value";

import { RuntimeActivityNotice } from "../runtime-activity-notice";

const runtime: RuntimeActivityPayload = {
  turn_id: "turn_001",
  turn_source: "user",
  current_tool: "Bash",
  idle_seconds: 42,
  elapsed_ms: 660_000,
  elapsed_seconds: 660,
  last_activity_kind: "tool_call",
  last_activity_detail: "running command",
};

function providerErrorEvent(
  overrides: Partial<NonNullable<AgentEventPayload["provider_error"]>> = {}
): AgentEventPayload {
  return {
    type: "error",
    error: "provider authentication required",
    failure: { kind: "prompt_failure", summary: "provider authentication required" },
    provider_error: {
      code: "provider_auth_required",
      provider: "claude-code",
      next_action: "login",
      guidance: "run provider auth login for this provider",
      occurrence_count: 1,
      first_seen_at: "2026-09-05T14:02:00Z",
      last_seen_at: "2026-09-05T14:02:00Z",
      ...overrides,
    },
  };
}

describe("RuntimeActivityNotice", () => {
  it("hides an attributed supervisor stop", () => {
    const { container } = render(
      <RuntimeActivityNotice
        event={{ type: "error", stop_reason: "timeout", error: "inactivity" }}
      />
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("renders text-only failure details as an alert", () => {
    render(
      <RuntimeActivityNotice event={{ type: "error", text: "peer disconnected before response" }} />
    );
    expect(screen.getByRole("alert")).toHaveAttribute("data-tone", "destructive");
    expect(screen.getByTestId("session-error-detail")).toHaveTextContent(
      "peer disconnected before response"
    );
  });

  it("renders progress as a quiet neutral marker line", () => {
    const event: AgentEventPayload = {
      type: "runtime_progress",
      text: "Still working",
      runtime,
    };

    render(<RuntimeActivityNotice event={event} />);

    const notice = screen.getByTestId("runtime-activity-notice");
    // Progress is a neutral marker — no signal tone, no tinted card.
    expect(notice).toHaveAttribute("data-tone", "neutral");
    expect(screen.getByText("Still working")).toBeInTheDocument();
    expect(notice).toHaveTextContent("Still working · for 11m · Running…");
    expect(screen.getByTestId("runtime-activity-detail")).toHaveTextContent("Running…");
    const meta = screen.getByTestId("runtime-activity-meta");
    // One plain duration; idle time belongs to the status row.
    expect(meta).toHaveTextContent("for 11m");
    expect(meta).not.toHaveTextContent("idle");
    // Meta reads as language: sans, with tabular figures so the numbers stay aligned.
    expect(meta.className).not.toContain("font-mono");
    expect(meta.className).toContain("tabular-nums");
  });

  it("renders warnings with alert semantics", () => {
    const event: AgentEventPayload = {
      type: "runtime_warning",
      runtime: {
        ...runtime,
        current_tool: undefined,
        last_activity_detail: "no provider activity observed",
      },
    };

    render(<RuntimeActivityNotice event={event} />);

    expect(screen.getByRole("alert")).toHaveAttribute("data-tone", "warning");
    expect(screen.getByText("Warning")).toBeInTheDocument();
    expect(screen.getByTestId("runtime-activity-detail")).toHaveTextContent(
      "no provider activity observed"
    );
  });

  it("suppresses prompt lifecycle acknowledgements already represented by input state", () => {
    const { container } = render(
      <RuntimeActivityNotice event={{ type: "prompt_queued", text: "Prompt queued" }} />
    );

    expect(container).toBeEmptyDOMElement();
  });

  const quotaMarker = (kind: string, evidence: Record<string, unknown>): AgentEventPayload => ({
    type: "transcript_marker.created",
    marker: {
      kind: `transcript_marker.${kind}`,
      summary: "Daemon words",
      occurred_at: "2026-12-30T15:52:00Z",
      evidence,
    },
  });

  it("tells a wait for quota in one quiet line in the operator's language", () => {
    const waited = quotaMarker("provider_quota_wait", {
      status: "resumed",
      duration_ms: 6_720_000,
    });
    const { rerender } = render(
      <LocaleProvider locale="en">
        <RuntimeActivityNotice event={waited} />
      </LocaleProvider>
    );
    const line = screen.getByTestId("transcript-marker-notice");
    expect(line).toHaveTextContent(/^Waited 1h 52m for quota, then continued$/);
    expect(line).toHaveAttribute("data-tone", "neutral");
    expect(screen.queryByRole("alert")).toBeNull();
    rerender(
      <LocaleProvider locale="pt-BR">
        <RuntimeActivityNotice event={waited} />
      </LocaleProvider>
    );
    expect(screen.getByTestId("transcript-marker-notice")).toHaveTextContent(
      /^Aguardou a cota por 1h 52min e continuou$/
    );
  });

  it("draws the end of the attempts, and nothing for the start of a wait", () => {
    const { container, rerender } = render(
      <RuntimeActivityNotice event={quotaMarker("provider_quota_wait", { status: "started" })} />
    );
    expect(container).toBeEmptyDOMElement();
    rerender(
      <RuntimeActivityNotice
        event={quotaMarker("provider_quota_wait", { reason: "attempt_limit" })}
      />
    );
    expect(screen.getByTestId("transcript-marker-notice")).toHaveTextContent(
      "Stopped continuing by itself after repeated quota refusals"
    );
  });

  it("keeps the text of a stopped message only when no message in the transcript shows it", () => {
    const { container, rerender } = render(
      <RuntimeActivityNotice
        event={quotaMarker("prompt_not_sent", { authored_text: "Check the totals" })}
      />
    );
    expect(screen.getByTestId("transcript-marker-notice")).toHaveTextContent(
      "Not sent Check the totals"
    );
    rerender(
      <RuntimeActivityNotice
        event={quotaMarker("prompt_not_sent", {
          authored_text: "Check the totals",
          user_turn_id: "turn-1",
        })}
      />
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("shows the unsent operator message and the reason before dispatch", () => {
    const event: AgentEventPayload = {
      type: "transcript_marker.created",
      marker: {
        kind: "transcript_marker.prompt_dropped",
        summary: "Queued input failed before dispatch.",
        occurred_at: "2026-08-03T18:00:00Z",
        evidence: {
          queue_status: "failed",
          authored_text: "Check the totals",
          failure_code: "timeout",
        },
      },
    };
    const { rerender } = render(
      <LocaleProvider locale="en">
        <RuntimeActivityNotice event={event} />
      </LocaleProvider>
    );
    const notice = screen.getByRole("alert");
    expect(notice).toHaveTextContent("Queued message not sent. The request timed out.");
    expect(notice).toHaveTextContent("Check the totals");
    rerender(
      <LocaleProvider locale="pt-BR">
        <RuntimeActivityNotice event={event} />
      </LocaleProvider>
    );
    const translated = screen.getByRole("alert");
    expect(translated).toHaveTextContent(
      "Mensagem da fila não enviada. O prazo da solicitação terminou."
    );
    expect(translated).toHaveTextContent("Check the totals");
  });

  it.each(["prompt_queued", "prompt_interrupted", "prompt_dropped", "prompt_cancel"])(
    "suppresses %s acknowledgement markers represented by input state",
    markerKind => {
      const { container } = render(
        <RuntimeActivityNotice
          event={{
            type: "transcript_marker.created",
            marker: {
              kind: `transcript_marker.${markerKind}`,
              summary: "Prompt lifecycle acknowledgement.",
              occurred_at: "2026-08-03T18:00:00Z",
            },
          }}
        />
      );

      expect(container).toBeEmptyDOMElement();
    }
  );

  // VC-07: how the operator's message reached the turn is the one lifecycle
  // line the transcript keeps, from the daemon's own marker evidence.
  it.each([
    ["injected", "steer_ext-injected", "Steered — delivered into the live turn"],
    [
      "pending_injection",
      "pending_injection",
      "Steered — the agent sees it when the current tool finishes",
    ],
    ["interrupt_fallback", "interrupt_fallback", "Steered — interrupted and replaced"],
  ] as const)("renders a steered prompt marker as its %s meta line", (kind, delivery, text) => {
    render(
      <RuntimeActivityNotice
        event={{
          type: "transcript_marker.created",
          marker: {
            kind: "transcript_marker.prompt_steered",
            summary: "Steer delivered.",
            occurred_at: "2026-08-03T18:00:00Z",
            evidence: { steer_delivery: delivery === "steer_ext-injected" ? "injected" : delivery },
          },
        }}
      />
    );
    const notice = screen.getByTestId("steer-marker-notice");
    expect(notice).toHaveAttribute("data-steer", kind);
    expect(notice).toHaveAttribute("role", "status");
    expect(screen.getByTestId("steer-marker-text")).toHaveTextContent(text);
  });

  it("renders a superseded steer quieter and a queued prompt with its former position", () => {
    const { unmount } = render(
      <RuntimeActivityNotice
        event={{
          type: "transcript_marker.created",
          marker: {
            kind: "transcript_marker.prompt_superseded",
            summary: "Superseded.",
            occurred_at: "2026-08-03T18:00:00Z",
          },
        }}
      />
    );
    expect(screen.getByTestId("steer-marker-notice")).toHaveAttribute("data-steer", "superseded");
    expect(screen.getByTestId("steer-marker-text")).toHaveTextContent(
      "Superseded by your next steer"
    );
    unmount();

    render(
      <RuntimeActivityNotice
        event={{
          type: "transcript_marker.created",
          marker: {
            kind: "transcript_marker.prompt_accepted",
            summary: "Prompt accepted.",
            occurred_at: "2026-08-03T18:00:00Z",
            evidence: { queue_position: 2 },
          },
        }}
      />
    );
    expect(screen.getByTestId("steer-marker-notice")).toHaveAttribute("data-steer", "queued");
    expect(screen.getByTestId("steer-marker-text")).toHaveTextContent("From the queue");
    expect(screen.getByTestId("steer-marker-meta")).toHaveTextContent("was #2");
  });

  it("renders session errors with alert semantics and failure detail", () => {
    render(
      <RuntimeActivityNotice
        event={{
          type: "error",
          error:
            '{"code":-32603,"message":"Internal error","data":{"error":"peer disconnected before response"}}',
          failure: {
            kind: "process_exit",
            summary: "peer disconnected before response",
          },
        }}
      />
    );

    expect(screen.getByRole("alert")).toHaveAttribute("data-tone", "destructive");
    const notice = screen.getByTestId("session-error-notice");
    expect(notice).toHaveTextContent("Session failed");
    // The failure kind is diagnostic: it rides on an attribute, never on screen.
    expect(notice).toHaveAttribute("data-failure-kind", "process_exit");
    expect(notice).not.toHaveTextContent("process_exit");
    expect(screen.getByTestId("session-error-detail")).toHaveTextContent(
      "peer disconnected before response"
    );
  });

  it.each([
    {
      shape: "the cause of an adapter that puts it in data.details",
      error:
        '{"code":-32603,"message":"Internal error","data":{"details":"stream disconnected before completion"}}',
      text: /^stream disconnected before completion$/,
    },
    {
      shape: "a classified failure without its JSON and its metadata",
      error:
        '{"code":-32603,"message":"Internal error","data":{"details":"Selected model is at capacity"}}; provider_failure_kind=transient; next_action=retry; guidance=retry after the provider recovers',
      text: /^The provider did not complete the request\. .* Selected model is at capacity$/,
    },
    {
      shape: "a Codex error code that an older daemon stored",
      error:
        '{"code":-32603,"message":"Internal error","data":{"codexErrorInfo":"modelNotFound","details":"The model gpt-0 does not exist"}}',
      text: /^The provider does not offer this model .* The model gpt-0 does not exist$/,
    },
    {
      shape: "a message with the generic prefix",
      error: '{"code":-32603,"message":"Internal error: Prompt is too long"}',
      text: /^Prompt is too long$/,
    },
    {
      shape: "a failure without any cause",
      error: '{"code":-32603,"message":"Internal error"}',
      text: /^The session stopped before completing this turn\.$/,
    },
  ])("shows $shape in plain words when only the turn failed", ({ error, text }) => {
    render(
      <RuntimeActivityNotice
        event={{ type: "error", error, failure: { kind: "prompt_failure", summary: error } }}
      />
    );

    expect(screen.getByTestId("session-error-notice")).toHaveTextContent("This turn failed");
    expect(screen.getByTestId("session-error-detail")).toHaveTextContent(text);
  });

  it("renders an auth lapse as a provider notice naming the provider, with the status command one step deeper", async () => {
    render(<RuntimeActivityNotice event={providerErrorEvent()} />);

    const notice = screen.getByTestId("session-error-notice");
    expect(screen.getByRole("alert")).toBe(notice);
    expect(notice).toHaveAttribute("data-tone", "destructive");
    expect(notice).toHaveAttribute("data-provider-error", "provider_auth_required");
    expect(notice).toHaveAttribute("data-provider-next-action", "login");
    expect(screen.getByTestId("provider-error-subject")).toHaveTextContent(
      "claude-code needs sign-in"
    );
    expect(notice).not.toHaveTextContent("daemon");
    expect(screen.queryByTestId("provider-error-command")).not.toBeInTheDocument();
    // The real recovery command, with a literal placeholder — never an interpolated shell string.
    fireEvent.click(screen.getByRole("button", { name: "How to check sign-in" }));
    expect(await screen.findByTestId("provider-error-command")).toHaveTextContent(
      "compozy provider auth status <provider> --remote"
    );
    // The session survives: no "Session failed", no raw code or failure kind in the sentence.
    expect(notice).not.toHaveTextContent("Session failed");
    expect(notice).not.toHaveTextContent("provider_auth_required");
    expect(notice).not.toHaveTextContent("prompt_failure");
    expect(screen.queryByTestId("provider-error-occurrence")).not.toBeInTheDocument();
  });

  it.each([
    { next_action: "bind_secret", subject: "claude-code credential needs updating" },
    { next_action: "inspect", subject: "claude-code authentication failed" },
  ])(
    "renders the daemon's $next_action auth recovery without sign-in copy",
    ({ next_action, subject }) => {
      render(<RuntimeActivityNotice event={providerErrorEvent({ next_action })} />);

      const notice = screen.getByTestId("session-error-notice");
      expect(notice).toHaveAttribute("data-provider-next-action", next_action);
      expect(screen.getByTestId("provider-error-subject")).toHaveTextContent(subject);
      expect(notice).not.toHaveTextContent("sign-in");
      expect(notice).not.toHaveTextContent("signed in");
      expect(screen.queryByTestId("provider-error-command")).not.toBeInTheDocument();
    }
  );

  it("renders a rate limit as a wait-then-retry notice with occurrence context on repeats", () => {
    render(
      <RuntimeActivityNotice
        event={providerErrorEvent({
          code: "provider_rate_limited",
          next_action: "retry",
          occurrence_count: 3,
          first_seen_at: "2026-09-05T14:02:00Z",
          last_seen_at: "2026-09-05T14:09:00Z",
          retry_at: "2026-11-03T09:00:00",
        })}
      />
    );

    const notice = screen.getByTestId("session-error-notice");
    expect(notice).toHaveAttribute("data-provider-next-action", "retry");
    expect(screen.getByTestId("provider-error-subject")).toHaveTextContent(
      "claude-code is rate limited"
    );
    expect(screen.getByTestId("session-error-detail")).toHaveTextContent(
      "Wait for the provider to recover, then send your message again."
    );
    expect(screen.getByTestId("provider-error-reset")).toHaveTextContent(
      "The provider accepts requests again on Nov 3, 09:00."
    );
    const occurrence = screen.getByTestId("provider-error-occurrence");
    expect(occurrence).toHaveTextContent(/^3 times since \d{1,2}:\d{2}/);
    expect(occurrence.className).toContain("tabular-nums");
  });

  it.each([
    { code: "provider_rate_limited", subject: "claude-code is rate limited" },
    { code: "provider_auth_required", subject: "claude-code authentication failed" },
  ])("offers Continue for a $code turn failure whose next step is handoff", ({ code, subject }) => {
    const requestContinue = vi.fn();
    render(
      <SessionDeriveContext value={requestContinue}>
        <RuntimeActivityNotice event={providerErrorEvent({ code, next_action: "handoff" })} />
      </SessionDeriveContext>
    );

    const notice = screen.getByTestId("session-error-notice");
    expect(notice).toHaveAttribute("data-provider-next-action", "handoff");
    expect(screen.getByTestId("provider-error-subject")).toHaveTextContent(subject);
    expect(screen.getByTestId("session-error-detail")).toHaveTextContent(
      "Continue this session with another agent or route."
    );
    const offer = screen.getByTestId("provider-error-continue");
    expect(offer).toHaveTextContent("Continue with another agent…");
    expect(requestContinue).not.toHaveBeenCalled();

    fireEvent.click(offer);
    // No source: the host that mounted this transcript continues its own session.
    expect(requestContinue).toHaveBeenCalledExactlyOnceWith();
  });

  it("keeps the handoff sentence but offers no button where no dialog can open", () => {
    render(
      <RuntimeActivityNotice
        event={providerErrorEvent({ code: "provider_rate_limited", next_action: "handoff" })}
      />
    );

    expect(screen.getByTestId("session-error-detail")).toHaveTextContent(
      "Continue this session with another agent or route."
    );
    expect(screen.queryByTestId("provider-error-continue")).not.toBeInTheDocument();
  });

  it.each([
    { code: "provider_auth_required", subject: "claude-code authentication failed" },
    { code: "provider_rate_limited", subject: "claude-code is rate limited" },
  ])(
    "falls back to neutral inspection for an unknown next_action on $code",
    ({ code, subject }) => {
      render(<RuntimeActivityNotice event={providerErrorEvent({ code, next_action: "wait" })} />);

      const notice = screen.getByTestId("session-error-notice");
      expect(notice).toHaveAttribute("data-provider-next-action", "inspect");
      expect(screen.getByTestId("provider-error-subject")).toHaveTextContent(subject);
      expect(notice).not.toHaveTextContent("sign-in");
    }
  );

  it("keeps the generic failure notice for error events without a known provider diagnostic", () => {
    render(
      <RuntimeActivityNotice
        event={{
          type: "error",
          error: "peer disconnected before response",
          failure: { kind: "process_exit", summary: "peer disconnected before response" },
          provider_error: null,
        }}
      />
    );

    expect(screen.getByTestId("session-error-notice")).toHaveTextContent("Session failed");
    expect(screen.getByTestId("session-error-notice")).toHaveAttribute(
      "data-failure-kind",
      "process_exit"
    );
    expect(screen.queryByTestId("provider-error-subject")).not.toBeInTheDocument();
  });

  it("renders transcript markers with marker semantics", () => {
    render(
      <RuntimeActivityNotice
        event={{
          type: "transcript_marker.created",
          text: "Runtime activity timed out.",
          title: "transcript_marker.prompt_timeout",
          raw: {
            kind: "transcript_marker.prompt_timeout",
            occurred_at: "2026-04-20T12:00:00Z",
            summary: "Runtime activity timed out.",
          },
        }}
      />
    );

    expect(screen.getByRole("alert")).toHaveAttribute("data-tone", "destructive");
    // The summary is the sentence; the raw kind string never reaches the screen —
    // it stays on `data-marker-kind` for diagnostics.
    expect(screen.getByTestId("transcript-marker-summary")).toHaveTextContent(
      "Runtime activity timed out."
    );
    const notice = screen.getByTestId("transcript-marker-notice");
    expect(notice).toHaveAttribute("data-marker-kind", "transcript_marker.prompt_timeout");
    expect(notice).not.toHaveTextContent("transcript_marker");
  });

  it("renders the post-stop marker as a neutral discard note, never as an alert", () => {
    render(
      <RuntimeActivityNotice
        event={{
          type: "transcript_marker.created",
          turn_id: "turn_9f2",
          text: "Late agent output discarded after the session stopped.",
          title: "transcript_marker.post_stop",
          raw: {
            kind: "transcript_marker.post_stop",
            occurred_at: "2026-09-05T12:00:00Z",
            summary: "Late agent output discarded after the session stopped.",
            evidence: { event_type: "agent_message" },
          },
        }}
      />
    );

    const notice = screen.getByTestId("transcript-marker-notice");
    expect(notice).toHaveAttribute("data-tone", "neutral");
    expect(notice).toHaveAttribute("role", "status");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.getByTestId("transcript-marker-summary")).toHaveTextContent(
      "The agent sent more output after you stopped it — discarded; the reply was not changed."
    );
    expect(notice).toHaveAttribute("data-marker-kind", "transcript_marker.post_stop");
    expect(notice).not.toHaveTextContent("transcript_marker");
  });

  it("renders the queue-cleared marker as a neutral attributed trace", () => {
    render(
      <RuntimeActivityNotice
        event={{
          type: "transcript_marker.created",
          turn_id: "turn_9f2",
          text: "Queued input removed by explicit clear.",
          title: "transcript_marker.queue_cleared",
          raw: {
            kind: "transcript_marker.queue_cleared",
            occurred_at: "2026-09-06T12:00:00Z",
            summary: "Queued input removed by explicit clear.",
            evidence: { actor_kind: "user", queue_entry_id: "inp_4d8", queue_status: "canceled" },
          },
        }}
      />
    );

    const notice = screen.getByTestId("transcript-marker-notice");
    expect(notice).toHaveAttribute("data-tone", "neutral");
    expect(notice).toHaveAttribute("role", "status");
    expect(screen.getByTestId("transcript-marker-summary")).toHaveTextContent(
      "You cleared the queue — a queued follow-up was removed"
    );
  });

  it("names another actor on the queue-cleared marker", () => {
    render(
      <RuntimeActivityNotice
        event={{
          type: "transcript_marker.created",
          marker: {
            kind: "transcript_marker.queue_cleared",
            occurred_at: "2026-09-06T12:00:00Z",
            summary: "Queued input removed by explicit clear.",
            evidence: { actor_id: "reviewer", actor_kind: "agent" },
          },
        }}
      />
    );
    expect(screen.getByTestId("transcript-marker-summary")).toHaveTextContent(
      "agent reviewer cleared the queue"
    );
  });

  it("renders the file-mutation verifier marker with warning semantics", () => {
    const summary =
      "1 file mutation failed and was not recovered in this turn. Verify the affected file before trusting completion claims.";
    render(
      <RuntimeActivityNotice
        event={{
          type: "transcript_marker.created",
          text: summary,
          title: "transcript_marker.file_mutation_unverified",
          raw: {
            kind: "transcript_marker.file_mutation_unverified",
            occurred_at: "2026-04-20T12:05:00Z",
            summary,
            evidence: { failure_count: 1, paths: ["checkout/retry.go"] },
          },
        }}
      />
    );

    const notice = screen.getByTestId("transcript-marker-notice");
    expect(notice).toHaveAttribute("data-tone", "warning");
    expect(screen.getByRole("alert")).toBe(notice);
    expect(notice).toHaveAttribute(
      "data-marker-kind",
      "transcript_marker.file_mutation_unverified"
    );
    expect(notice).not.toHaveTextContent("transcript_marker");
    expect(screen.getByTestId("transcript-marker-summary")).toHaveTextContent(summary);
  });

  it("warns in the words of the interface that the CompozyOS tools did not load", () => {
    const summary = "Tools unavailable.";
    render(
      <RuntimeActivityNotice
        event={{
          type: "transcript_marker.created",
          text: summary,
          title: "transcript_marker.tools_unavailable",
          raw: {
            kind: "transcript_marker.tools_unavailable",
            occurred_at: "2026-12-24T12:05:00Z",
            summary,
          },
        }}
      />
    );

    expect(screen.getByRole("alert")).toHaveAttribute("data-tone", "warning");
    expect(screen.getByTestId("transcript-marker-summary")).toHaveTextContent(
      "CompozyOS tools did not load. The agent works without them until your next message."
    );
  });

  it("does not render non-runtime events", () => {
    render(<RuntimeActivityNotice event={{ type: "agent_message", text: "hello" }} />);

    expect(screen.queryByTestId("runtime-activity-notice")).not.toBeInTheDocument();
  });

  // Invariant (`_uiux.md` S4): each recorded MCP reload renders one quiet line; a failed one names
  // the runtime and says the message wasn't sent, and an unreadable record renders nothing.
  it("renders one line per MCP reload outcome", () => {
    const reload = (raw: unknown): AgentEventPayload => ({ type: "session.mcp_reloaded", raw });
    const { rerender } = render(
      <RuntimeActivityNotice
        event={reload({ outcome: "applied", added: ["sentry"], removed: ["linear"] })}
      />
    );
    expect(screen.getByRole("status")).toHaveTextContent(
      "MCP servers updated · sentry added · linear removed"
    );

    rerender(<RuntimeActivityNotice event={reload({ outcome: "replayed", added: [] })} />);
    expect(screen.getByRole("status")).toHaveTextContent(
      "MCP servers updated · conversation continued from history"
    );

    rerender(
      <RuntimeActivityNotice
        event={reload({ outcome: "failed", added: ["sentry"], runtime: "Claude Code" })}
      />
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Couldn't start Claude Code with the new MCP servers · your message wasn't sent"
    );

    rerender(<RuntimeActivityNotice event={reload({ outcome: "unknown" })} />);
    expect(screen.queryByTestId("session-mcp-reload")).not.toBeInTheDocument();
  });
});
