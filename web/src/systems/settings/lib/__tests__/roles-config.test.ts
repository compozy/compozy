import { describe, expect, it } from "vitest";

import {
  rolesStatusFixture,
  settingsRolesConfigFixture,
  settingsRolesConfigWithFallbackFixture,
} from "../../mocks/roles-fixtures";
import {
  addFallbackEntry,
  applyRoleFieldEdit,
  applyRoleRuntimeEdit,
  clearRoleRuntime,
  removeFallbackEntry,
  ROLE_ORDER,
  setFallbackRuntime,
} from "../roles-config";
import { buildRolesViewModel } from "../roles-view-model";
import { collectRoleValidationErrors, fallbackFieldId } from "../roles-validation";

describe("applyRoleFieldEdit", () => {
  it("Should set one scalar field immutably without touching other roles or the original", () => {
    const next = applyRoleFieldEdit(
      settingsRolesConfigFixture,
      "auto_title",
      "model",
      "claude-haiku-4-5"
    );

    expect(next.auto_title.model).toBe("claude-haiku-4-5");
    expect(settingsRolesConfigFixture.auto_title.model).toBe("");
    expect(next).not.toBe(settingsRolesConfigFixture);
  });

  it("Should apply boolean edits immutably", () => {
    const toggled = applyRoleFieldEdit(settingsRolesConfigFixture, "auto_title", "enabled", false);
    expect(toggled.auto_title.enabled).toBe(false);
    expect(settingsRolesConfigFixture.auto_title.enabled).toBe(true);
  });
});

describe("fallback chain operations", () => {
  it("Should append an empty entry immutably", () => {
    const next = addFallbackEntry(settingsRolesConfigFixture, "auto_title");
    expect(next.auto_title.fallback_chain).toHaveLength(1);
    expect(next.auto_title.fallback_chain[0]).toEqual({
      provider: "",
      model: "",
      reasoning_effort: "",
      acp_options: [],
      command: "",
    });
    expect(settingsRolesConfigFixture.auto_title.fallback_chain).toHaveLength(0);
  });

  it("Should remove the entry at the given index", () => {
    const next = removeFallbackEntry(settingsRolesConfigWithFallbackFixture, "auto_title", 0);
    expect(next.auto_title.fallback_chain).toHaveLength(1);
    expect(next.auto_title.fallback_chain[0].provider).toBe("openai");
  });

  it("Should replace one entry's whole route immutably", () => {
    const next = setFallbackRuntime(settingsRolesConfigWithFallbackFixture, "auto_title", 1, {
      provider: "google",
      model: "gemini-3-pro",
      reasoning_effort: "high",
      speed: "fast",
      acp_options: [{ id: "thinking", bool_value: true }],
    });
    expect(next.auto_title.fallback_chain[1]).toEqual({
      provider: "google",
      model: "gemini-3-pro",
      reasoning_effort: "high",
      speed: "fast",
      acp_options: [{ id: "thinking", bool_value: true }],
      command: "",
    });
    expect(settingsRolesConfigWithFallbackFixture.auto_title.fallback_chain[1].provider).toBe(
      "openai"
    );
  });

  it("Should keep the route account command when its runtime changes", () => {
    const command = "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp";
    const withCommand = {
      ...settingsRolesConfigWithFallbackFixture,
      auto_title: {
        ...settingsRolesConfigWithFallbackFixture.auto_title,
        fallback_chain: settingsRolesConfigWithFallbackFixture.auto_title.fallback_chain.map(
          (entry, index) => (index === 0 ? { ...entry, command } : entry)
        ),
      },
    };
    const next = setFallbackRuntime(withCommand, "auto_title", 0, {
      provider: "anthropic",
      model: "claude-opus-4-8",
      reasoning_effort: "high",
      speed: "",
    });
    expect(next.auto_title.fallback_chain[0]?.command).toBe(command);
  });
});

describe("role runtime edits", () => {
  it("Should save only supported fields and restore automatic review", () => {
    const next = applyRoleRuntimeEdit(settingsRolesConfigFixture, "action_review", {
      provider: "openai",
      model: "gpt-5",
      reasoning_effort: "low",
      speed: "fast",
      acp_options: [],
    });
    expect(next.action_review).toEqual({
      enabled: true,
      provider: "openai",
      model: "gpt-5",
      reasoning_effort: "low",
    });
    expect(clearRoleRuntime(next, "action_review").action_review).toEqual(
      settingsRolesConfigFixture.action_review
    );
  });
  it("Should write provider, model and reasoning together so a route is never half-applied", () => {
    const next = applyRoleRuntimeEdit(settingsRolesConfigFixture, "auto_title", {
      provider: "anthropic",
      model: "claude-haiku-4-5",
      reasoning_effort: "medium",
      speed: "fast",
      acp_options: [{ id: "context", value_id: "1m" }],
    });

    expect(next.auto_title.provider).toBe("anthropic");
    expect(next.auto_title.model).toBe("claude-haiku-4-5");
    expect(next.auto_title.reasoning_effort).toBe("medium");
    expect(next.auto_title.speed).toBe("fast");
    expect(next.auto_title.acp_options).toEqual([{ id: "context", value_id: "1m" }]);
    expect(settingsRolesConfigFixture.auto_title.provider).toBe("");
  });

  it("Should clear all three routing keys back to inherit", () => {
    const routed = applyRoleRuntimeEdit(settingsRolesConfigFixture, "auto_title", {
      provider: "anthropic",
      model: "claude-haiku-4-5",
      reasoning_effort: "medium",
      speed: "fast",
      acp_options: [{ id: "context", value_id: "1m" }],
    });
    const cleared = clearRoleRuntime(routed, "auto_title");

    expect(cleared.auto_title.provider).toBe("");
    expect(cleared.auto_title.model).toBe("");
    expect(cleared.auto_title.reasoning_effort).toBe("");
    expect(cleared.auto_title.speed).toBeUndefined();
    expect(cleared.auto_title.acp_options).toEqual([]);
    expect(routed.auto_title.model).toBe("claude-haiku-4-5");
  });
});

describe("buildRolesViewModel", () => {
  it("Should return surviving roles in fixed product order regardless of API order", () => {
    const models = buildRolesViewModel(rolesStatusFixture.roles, settingsRolesConfigFixture);
    expect(models.map(model => model.role)).toEqual([...ROLE_ORDER]);
  });

  it("Should flatten draft values and preserve null effective values without fabrication", () => {
    const models = buildRolesViewModel(rolesStatusFixture.roles, settingsRolesConfigFixture);
    const autoTitle = models.find(model => model.role === "auto_title");

    expect(autoTitle?.runtime.model).toBe("");
    expect(autoTitle?.effective.model).toBeNull();
    expect(autoTitle?.routeSummary).toBeNull();
  });

  it("Should expose routing state the header reads without inventing a route", () => {
    const routed = applyRoleRuntimeEdit(settingsRolesConfigFixture, "auto_title", {
      provider: "anthropic",
      model: "claude-haiku-4-5",
      reasoning_effort: "",
      speed: "",
    });
    const models = buildRolesViewModel(rolesStatusFixture.roles, routed);
    const autoTitle = models.find(model => model.role === "auto_title");

    expect(autoTitle?.hasRuntimeOverride).toBe(true);
    expect(autoTitle?.routeSummary).toBeNull();
  });
});

describe("collectRoleValidationErrors", () => {
  it("Should report one error per incomplete fallback route, in product order", () => {
    const config = addFallbackEntry(
      addFallbackEntry(settingsRolesConfigFixture, "auto_title"),
      "auto_title"
    );
    const errors = collectRoleValidationErrors(config);

    expect(errors.map(error => error.id)).toEqual([
      fallbackFieldId("auto_title", 0),
      fallbackFieldId("auto_title", 1),
    ]);
    expect(errors[0].message).toBe("Choose a provider and model.");
  });

  it("Should accept a fully specified fallback entry", () => {
    expect(collectRoleValidationErrors(settingsRolesConfigWithFallbackFixture)).toHaveLength(0);
  });
});
