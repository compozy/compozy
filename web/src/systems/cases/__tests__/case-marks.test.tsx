import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { TooltipProvider } from "@compozy/ui";

import { EvidenceLine, EvidenceTag } from "../components/evidence";
import { ExternalLink } from "../components/external-link";
import { CaseStateLabel } from "../components/outcome-mark";
import { UntrustedText } from "../components/untrusted-text";
import { CASE_STATES, type CaseState } from "../types";

const EN: Record<CaseState, string> = {
  needs_operator: "Needs you",
  stalled: "Stuck",
  in_progress: "In progress",
  failed: "Failed",
  regressed: "Came back",
  delivered: "Delivered",
  resolved: "Resolved",
  no_action: "No action needed",
  settled: "Ended, no result recorded",
  unknown: "Unknown",
};

const PT_BR: Record<CaseState, string> = {
  needs_operator: "Precisa de você",
  stalled: "Travado",
  in_progress: "Em andamento",
  failed: "Falhou",
  regressed: "Voltou a ocorrer",
  delivered: "Entregue",
  resolved: "Resolvido",
  no_action: "Nenhuma ação necessária",
  settled: "Encerrado sem resultado registrado",
  unknown: "Desconhecido",
};

const initialLocale = getLocalePreference();

afterEach(() => {
  act(() => setLocalePreference(initialLocale));
});

function stateLabel(state: CaseState) {
  const { container } = render(<CaseStateLabel data={{ state, worked: true }} />);
  return container.querySelector<HTMLElement>(`[data-state="${state}"]`);
}

describe("case state labels (WT-001, WT-010)", () => {
  it.each(CASE_STATES)("Should name the state %s in words beside its mark", state => {
    const label = stateLabel(state);

    expect(label).toHaveTextContent(EN[state]);
    expect(label?.querySelector("svg, [data-slot]")).not.toBeNull();
  });

  it("Should give the success tone to a resolved case, never to an ended or delivered one", () => {
    expect(stateLabel("resolved")?.querySelector(".text-success")).not.toBeNull();
    for (const state of ["settled", "delivered", "no_action"] as const) {
      expect(stateLabel(state)?.querySelector(".text-success"), state).toBeNull();
    }
  });

  it("Should say that no work started on a signal that no agent touched", () => {
    render(<CaseStateLabel data={{ state: "settled", worked: false }} />);

    expect(screen.getByText("No work started")).toBeInTheDocument();
  });

  it("Should read an ended case with an unclear result as ended, not as a success", () => {
    render(
      <CaseStateLabel
        data={{
          state: "settled",
          worked: true,
          outcome: { kind: "pull_request", evidence: "recorded", stated_by: "forge", strength: 0 },
        }}
      />
    );

    expect(screen.getByText("Ended, result unclear")).toBeInTheDocument();
  });

  it("Should name every state in Brazilian Portuguese", () => {
    act(() => setLocalePreference("pt-BR"));
    for (const state of CASE_STATES) {
      expect(stateLabel(state)).toHaveTextContent(PT_BR[state]);
    }
  });
});

describe("link evidence (WT-002)", () => {
  it("Should draw each kind of link with its own line shape", () => {
    const { container } = render(
      <>
        <EvidenceLine evidence="recorded" />
        <EvidenceLine evidence="derived" />
        <EvidenceLine evidence="unknown" />
      </>
    );
    const dash = (evidence: string) =>
      container
        .querySelector(`[data-evidence="${evidence}"] line`)
        ?.getAttribute("stroke-dasharray") ?? null;

    expect(new Set([dash("recorded"), dash("derived"), dash("unknown")]).size).toBe(3);
  });

  it("Should name a derived or missing link in words and keep a recorded one silent", () => {
    render(
      <TooltipProvider>
        <EvidenceTag evidence="derived" />
        <EvidenceTag evidence="unknown" />
        <span data-testid="recorded">
          <EvidenceTag evidence="recorded" />
        </span>
      </TooltipProvider>
    );

    expect(screen.getByRole("button", { name: "Derived" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Missing record" })).toBeInTheDocument();
    expect(screen.getByTestId("recorded")).toBeEmptyDOMElement();
  });
});

describe("external links (WT-003)", () => {
  it("Should open an http or https URL outside, with the host first", () => {
    render(<ExternalLink url="https://ci.example.test/builds/1042?tab=log" />);
    const link = screen.getByRole("link");

    expect(link).toHaveAttribute("href", "https://ci.example.test/builds/1042?tab=log");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", expect.stringContaining("noopener"));
    expect(link.textContent?.startsWith("ci.example.test")).toBe(true);
  });

  it.each([
    "javascript:alert(1)",
    "file:///etc/passwd",
    "data:text/html,<b>x</b>",
    "ftp://files.example.test/a",
  ])("Should show %s as plain text with no control", url => {
    const { container } = render(<ExternalLink url={url} />);

    expect(screen.queryByRole("link")).toBeNull();
    expect(container).toHaveTextContent(url);
  });

  it("Should render nothing without a URL", () => {
    const { container } = render(<ExternalLink url={undefined} />);

    expect(container).toBeEmptyDOMElement();
  });
});

describe("untrusted text (WT-004)", () => {
  it("Should show markup as text, not as elements", () => {
    const { container } = render(
      <UntrustedText>{'<img src=x onerror="alert(1)"><b>bold</b>'}</UntrustedText>
    );

    expect(container.querySelector("img, b")).toBeNull();
    expect(container).toHaveTextContent('<img src=x onerror="alert(1)"><b>bold</b>');
  });

  it("Should isolate a change of direction from the words around it", () => {
    render(
      <p>
        Before <UntrustedText>{"\u202Eevil\u202C"}</UntrustedText> after
      </p>
    );
    const isolated = screen.getByText("\u202Eevil\u202C");

    expect(isolated.tagName).toBe("BDI");
    expect(isolated).toHaveAttribute("dir", "auto");
  });
});
