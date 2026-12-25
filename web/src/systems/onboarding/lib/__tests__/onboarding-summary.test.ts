// Suite: onboarding footer summary
// Invariant: the footer states what Continue will save, and a failed save or an unmet requirement
// replaces it under its own name.
// Boundary IN: the pure step + view-model -> summary projection.
// Boundary OUT: wizard orchestration and the rendered footer.
import { describe, expect, it } from "vitest";

import { onboardingSummary, type OnboardingSummaryInput } from "../onboarding-summary";

function input(overrides: Partial<OnboardingSummaryInput> = {}): OnboardingSummaryInput {
  return {
    step: 1,
    commitError: null,
    configurationError: null,
    runtime: {
      providerName: "Claude Code",
      modelName: "Claude Opus 4.8",
      reasoningLabel: "High",
      authMode: "native_cli",
      envVar: "",
    },
    workspaces: [{ name: "compozy" }],
    ...overrides,
  };
}

describe("onboardingSummary", () => {
  it("Should name the provider, model, effort and sign-in on the runtime step", () => {
    expect(onboardingSummary(input())).toEqual({
      label: "Saves as your default",
      value: "Claude Code · Claude Opus 4.8 · High · Existing sign-in",
      tone: "neutral",
    });
  });

  it("Should name the bound environment variable when the key is bound", () => {
    const summary = onboardingSummary(
      input({
        runtime: {
          providerName: "OpenRouter",
          modelName: "Grok 4",
          reasoningLabel: null,
          authMode: "bound_secret",
          envVar: " OPENROUTER_API_KEY ",
        },
      })
    );

    expect(summary.value).toBe("OpenRouter · Grok 4 · API key from OPENROUTER_API_KEY");
  });

  it("Should fall back to a generic API-key phrase before an env var is typed", () => {
    const summary = onboardingSummary(
      input({
        runtime: {
          providerName: "OpenRouter",
          modelName: "Grok 4",
          reasoningLabel: null,
          authMode: "bound_secret",
          envVar: "",
        },
      })
    );

    expect(summary.value).toBe("OpenRouter · Grok 4 · API key");
  });

  it("Should say nothing is selected rather than render an empty runtime line", () => {
    const summary = onboardingSummary(
      input({
        runtime: {
          providerName: "",
          modelName: "",
          reasoningLabel: null,
          authMode: "native_cli",
          envVar: "",
        },
      })
    );

    expect(summary).toEqual({
      label: "Saves as your default",
      value: "Nothing selected yet — pick a provider and model.",
      tone: "neutral",
    });
  });

  it("Should count and name the workspaces on the workspace step", () => {
    const summary = onboardingSummary(
      input({ step: 2, workspaces: [{ name: "compozy" }, { name: "infra" }] })
    );

    expect(summary).toEqual({
      label: "Projects",
      value: "2 folders · compozy, infra",
      tone: "neutral",
    });
  });

  it("Should report an empty workspace count", () => {
    const summary = onboardingSummary(input({ step: 2, workspaces: [] }));

    expect(summary).toEqual({
      label: "Projects",
      value: "None yet",
      tone: "neutral",
    });
  });

  it("Should replace the summary with the missing answer on any step", () => {
    const message = "Enter the environment variable the provider expects.";

    for (const step of [1, 2]) {
      expect(onboardingSummary(input({ step, configurationError: message }))).toEqual({
        label: "Needs an answer",
        value: message,
        tone: "destructive",
      });
    }
  });

  it.each([
    ["en", "Couldn't save"],
    ["pt-BR", "Não foi possível salvar"],
  ] as const)("Should report a failed save in %s before a missing answer", (locale, label) => {
    const message = "Provider write failed.";

    for (const step of [1, 2]) {
      expect(
        onboardingSummary(
          input({
            step,
            commitError: message,
            configurationError: "Enter the environment variable the provider expects.",
          }),
          locale
        )
      ).toEqual({ label, value: message, tone: "destructive" });
    }
  });

  it("Should ignore a blank error string", () => {
    expect(onboardingSummary(input({ commitError: "   ", configurationError: "   " })).tone).toBe(
      "neutral"
    );
  });
});
