// Suite: Session status line wrapper contract
// Invariant: SessionStatusLine forwards intrinsic span props while retaining its daemon-derived
// content, and a continued/forked session shows its origin as a pill that opens the source only
// while the source is readable; other lineage kinds show nothing. A moved copy is sealed: it shows
// "Moved to {name}" and no runtime state. The compact head origin keeps a short label, names the
// source on hover or focus, and links only a readable source.
// After a restart, the line says Interrupted with the reason, or Idle. It never says Done. A reason
// that this build does not know gets the general text in each language.
// Boundary IN: SessionStatusLine public component props and the origin view model.
// Boundary OUT: Topbar placement and daemon session-state derivation.
import { getLocalePreference, setLocalePreference, type Locale } from "@compozy/i18n";
import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import { continuedSessionFixture } from "../../mocks/derive-fixtures";
import { primarySessionFixture } from "../../mocks/fixtures";
import { sessionOriginView } from "../../lib/session-origin";
import type { SessionPayload } from "../../types";
import { SessionStatusLine } from "../session-status-line";

describe("SessionStatusLine", () => {
  it("Should forward native span props", () => {
    const onClick = vi.fn();
    render(
      <SessionStatusLine
        aria-label="Current session identity"
        className="consumer-status-line"
        data-testid="custom-session-status"
        onClick={onClick}
        session={primarySessionFixture}
      />
    );

    const status = screen.getByTestId("custom-session-status");
    expect(status).toHaveAttribute("aria-label", "Current session identity");
    expect(status).toHaveClass("consumer-status-line");
    fireEvent.click(status);
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  const interrupted = (reason: string): SessionPayload => ({
    ...primarySessionFixture,
    state: "stopped",
    stop_reason: "shutdown",
    badge: "needs-attention",
    restart: { state: "interrupted", can_continue: false, reason },
  });

  it.each<[Locale, string, string]>([
    ["en", "Interrupted", "The agent could not continue"],
    ["pt-BR", "Interrompida", "O agente não conseguiu continuar"],
  ])(
    "UT-005: Should give an unknown restart reason the general text in %s",
    (locale, word, text) => {
      const previous = getLocalePreference();
      onTestFinished(() => act(() => setLocalePreference(previous)));
      act(() => setLocalePreference(locale));
      const { rerender } = render(
        <SessionStatusLine session={interrupted("reason_of_a_newer_daemon")} />
      );

      expect(screen.getByTestId("session-status-badge")).toHaveTextContent(word);
      expect(screen.getByTestId("session-status-reason")).toHaveTextContent(text);
      // The window head has no room for the words, so only assistive tech reads them.
      rerender(
        <SessionStatusLine session={interrupted("reason_of_a_newer_daemon")} showState={false} />
      );
      expect(screen.getByTestId("session-status-meta")).toHaveTextContent(`${word}. ${text}`);
    }
  );

  it("Should name a known restart reason", () => {
    render(<SessionStatusLine session={interrupted("directory_missing")} />);
    expect(screen.getByTestId("session-status-reason")).toHaveTextContent(
      "The project folder is missing"
    );
  });

  it.each<{ badge: SessionPayload["badge"]; state: string; word: string }>([
    { badge: "idle", state: "idle", word: "Idle" },
    { badge: "waiting", state: "continuing", word: "Continuing" },
  ])("Should say $word for a released session that is $state", ({ badge, state, word }) => {
    render(
      <SessionStatusLine
        session={{
          ...interrupted("unused"),
          badge,
          restart: { state, can_continue: false },
        }}
      />
    );
    expect(screen.getByTestId("session-status-badge")).toHaveTextContent(word);
    expect(screen.queryByTestId("session-status-reason")).not.toBeInTheDocument();
  });

  it("Should link a continued session to its source by the source's agent", () => {
    const child = continuedSessionFixture();
    const onOpenSource = vi.fn();
    render(
      <SessionStatusLine
        onOpenOriginSource={onOpenSource}
        origin={sessionOriginView(child, { title: "Refactor flaky manager tests" })}
        session={child}
      />
    );

    const pill = screen.getByTestId("session-origin-pill");
    expect(pill).toHaveTextContent("Continued from Claude");
    expect(pill).toHaveAttribute("data-link", "true");
    fireEvent.click(pill);
    expect(onOpenSource).toHaveBeenCalledExactlyOnceWith(child.lineage?.parent_session_id);
  });

  it("Should keep the words but not the link once the source is gone", () => {
    const child = continuedSessionFixture();
    const onOpenSource = vi.fn();
    render(
      <SessionStatusLine
        onOpenOriginSource={onOpenSource}
        origin={sessionOriginView(child, null)}
        session={child}
      />
    );

    const pill = screen.getByTestId("session-origin-pill");
    expect(pill).toHaveTextContent("Continued from Claude");
    expect(pill).toHaveAttribute("data-link", "false");
    expect(pill.tagName).toBe("SPAN");
    fireEvent.click(pill);
    expect(onOpenSource).not.toHaveBeenCalled();
  });

  it("Should shorten the head origin and name the source on keyboard focus", async () => {
    const child = continuedSessionFixture();
    const onOpenSource = vi.fn();
    render(
      <SessionStatusLine
        compactOrigin
        onOpenOriginSource={onOpenSource}
        origin={sessionOriginView(child, { title: "Refactor flaky manager tests" })}
        session={child}
      />
    );

    const pill = screen.getByTestId("session-origin-pill");
    expect(pill).toHaveAttribute("data-compact", "true");
    expect(pill).toHaveTextContent(/^Continued$/);
    expect(pill).toHaveAccessibleName("Continued from Claude. Open the source session");
    await userEvent.setup().tab();
    expect(pill).toHaveFocus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent("Continued from Claude");
    fireEvent.click(pill);
    expect(onOpenSource).toHaveBeenCalledExactlyOnceWith(child.lineage?.parent_session_id);
  });

  it("Should keep a focusable compact origin without a link once the source is gone", async () => {
    const child = continuedSessionFixture();
    const onOpenSource = vi.fn();
    render(
      <SessionStatusLine
        compactOrigin
        onOpenOriginSource={onOpenSource}
        origin={sessionOriginView(child, null)}
        session={child}
      />
    );

    const pill = screen.getByTestId("session-origin-pill");
    expect(pill).toHaveAttribute("data-link", "false");
    expect(pill.tagName).toBe("SPAN");
    expect(pill).toHaveAttribute("tabindex", "0");
    expect(pill).toHaveAttribute("aria-label", "Continued from Claude");
    await userEvent.setup().tab();
    expect(pill).toHaveFocus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "Continued from Claude · Source unavailable"
    );
    fireEvent.click(pill);
    expect(onOpenSource).not.toHaveBeenCalled();
  });

  it.each([true, false])(
    "Should show only the move on a moved copy, with no runtime state (showState %s)",
    showState => {
      const moved: SessionPayload = {
        ...primarySessionFixture,
        archived_at: "2026-12-08T21:30:12Z",
        badge: "running",
      };
      render(<SessionStatusLine movedTo="devbox" session={moved} showState={showState} />);

      const status = screen.getByTestId("session-status-meta");
      expect(screen.getByTestId("session-status-moved")).toHaveTextContent("Moved to devbox");
      expect(screen.queryByTestId("session-status-badge")).not.toBeInTheDocument();
      expect(screen.queryByTestId("agent-status-dot")).not.toBeInTheDocument();
      expect(screen.queryByTestId("session-status-archived")).not.toBeInTheDocument();
      expect(status).not.toHaveTextContent("Working");
    }
  );

  it.each(["spawn", "provenance", "recovery"] as const)(
    "Should show no origin for a %s child",
    kind => {
      const child: SessionPayload = {
        ...continuedSessionFixture(),
        lineage: { ...continuedSessionFixture().lineage!, kind },
      };
      expect(sessionOriginView(child, { title: "Source" })).toBeNull();
    }
  );
});
