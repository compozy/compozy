// Suite: session diagnostics notice
// Invariant: the daemon's findings about a session reach the operator in the
// daemon's own words — a session whose folder is gone reads "Session folder is
// missing" with the message the API delivered, never a restatement. A session
// with no findings draws nothing at all, so the rail that holds it stays empty.
// Owning layer: unit (systems/session/components)
import { LocaleProvider } from "@compozy/i18n/react";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { SessionPayload } from "../../types";
import { SessionDiagnosticsNotice } from "../session-diagnostics-notice";

/** The finding the daemon sends for a session whose directory is gone. */
const MISSING_FOLDER = {
  id: "session_directory_missing:sess-orphan",
  code: "session_directory_missing",
  severity: "warn",
  category: "session",
  title: "Session folder is missing",
  message:
    "The session record exists but its folder is gone. You can inspect or remove the session.",
  data_freshness: "live",
};

describe("SessionDiagnosticsNotice", () => {
  it("Should show the daemon's finding with its own title and message", () => {
    render(
      <SessionDiagnosticsNotice
        session={{ diagnostics: [MISSING_FOLDER] } as Pick<SessionPayload, "diagnostics">}
      />
    );
    expect(screen.getByText("Session folder is missing")).toBeInTheDocument();
    expect(
      screen.getByText(
        "The session record exists but its folder is gone. You can inspect or remove the session."
      )
    ).toBeInTheDocument();
  });

  it("Should carry the daemon's severity so the icon is the only severity channel", () => {
    render(
      <SessionDiagnosticsNotice
        session={{ diagnostics: [MISSING_FOLDER] } as Pick<SessionPayload, "diagnostics">}
      />
    );
    expect(
      screen.getByText("Session folder is missing").closest("[data-severity]")
    ).toHaveAttribute("data-severity", "warn");
  });

  it("Should draw nothing for a session with no findings", () => {
    const { container } = render(
      <SessionDiagnosticsNotice
        session={{ diagnostics: [] } as Pick<SessionPayload, "diagnostics">}
      />
    );
    expect(container).toBeEmptyDOMElement();
    expect(screen.queryByTestId("session-diagnostics")).toBeNull();
  });

  it("Should draw nothing when the daemon sent no diagnostics at all", () => {
    const { container } = render(
      <SessionDiagnosticsNotice session={{} as Pick<SessionPayload, "diagnostics">} />
    );
    expect(container).toBeEmptyDOMElement();
  });

  // Invariant: the known finding reaches the operator in the selected language,
  // and a finding the web layer does not know keeps the daemon's own text.
  it("Should show the known finding in the selected language", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <SessionDiagnosticsNotice
          session={{ diagnostics: [MISSING_FOLDER] } as Pick<SessionPayload, "diagnostics">}
        />
      </LocaleProvider>
    );
    expect(screen.getByText("A pasta da sessão não existe")).toBeInTheDocument();
    expect(
      screen.getByText(
        "O registro da sessão existe, mas a pasta dela sumiu. Você pode inspecionar ou remover a sessão."
      )
    ).toBeInTheDocument();
  });

  it("Should keep the daemon's text for a finding it does not know", () => {
    const unknown = {
      ...MISSING_FOLDER,
      id: "workspace_root_missing:sess-orphan",
      code: "workspace_root_missing",
      title: "Workspace root is missing",
      message: "The workspace folder is gone.",
    };
    render(
      <LocaleProvider locale="pt-BR">
        <SessionDiagnosticsNotice
          session={{ diagnostics: [unknown] } as Pick<SessionPayload, "diagnostics">}
        />
      </LocaleProvider>
    );
    expect(screen.getByText("Workspace root is missing")).toBeInTheDocument();
    expect(screen.getByText("The workspace folder is gone.")).toBeInTheDocument();
  });
});
