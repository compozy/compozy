import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { DiagnosticsList } from "../diagnostics-list";

describe("DiagnosticsList", () => {
  it("Should render each finding's own title and message", () => {
    render(
      <DiagnosticsList
        items={[
          {
            id: "session_directory_missing:sess-1",
            severity: "warn",
            title: "Session folder is missing",
            message: "The session record exists but its folder is gone.",
          },
        ]}
      />
    );
    expect(screen.getByText("Session folder is missing")).toBeInTheDocument();
    expect(
      screen.getByText("The session record exists but its folder is gone.")
    ).toBeInTheDocument();
  });

  it("Should carry the severity on the alert so the icon is the only severity channel", () => {
    render(
      <DiagnosticsList
        items={[
          { id: "a", severity: "warn", title: "Warned", message: "Read this." },
          { id: "b", severity: "error", title: "Failed", message: "Read this too." },
          { id: "c", severity: "info", title: "Noted", message: "Read this as well." },
        ]}
      />
    );
    expect(screen.getByText("Warned").closest("[data-severity]")).toHaveAttribute(
      "data-severity",
      "warn"
    );
    expect(screen.getByText("Failed").closest("[data-severity]")).toHaveAttribute(
      "data-severity",
      "error"
    );
    expect(screen.getByText("Noted").closest("[data-severity]")).toHaveAttribute(
      "data-severity",
      "info"
    );
  });

  it("Should draw the suggested command when the finding carries one", () => {
    render(
      <DiagnosticsList
        items={[
          {
            id: "a",
            severity: "warn",
            title: "Plugin dropped",
            message: "No manifest found.",
            suggested_command: "compozy plugin reinstall legacy-tool",
          },
        ]}
      />
    );
    expect(screen.getByText("compozy plugin reinstall legacy-tool")).toBeInTheDocument();
  });

  it("Should render nothing when there is no finding", () => {
    const { container } = render(<DiagnosticsList items={[]} />);
    expect(container).toBeEmptyDOMElement();
  });
});
