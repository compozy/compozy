import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { describe, expect, it } from "vitest";

import {
  modelAvailabilityLabel,
  modelAvailabilityTone,
  modelRefreshStateTone,
  providerHealthTone,
  providerStateTone,
} from "../model-catalog-tones";

describe("model-catalog tones", () => {
  it("Should translate availability while preserving tones and unrecognized provider states", () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("pt-BR");
      expect(modelAvailabilityLabel("available_live")).toBe("atualizado");
      expect(modelAvailabilityLabel("available_stale")).toBe("desatualizado");
      expect(modelAvailabilityTone("available_stale")).toBe("warning");
      expect(modelAvailabilityLabel("future_provider_state")).toBe("future_provider_state");
    } finally {
      setLocalePreference(previous);
    }
  });

  it.each([
    ["available_live", "success", "live"],
    ["available_stale", "warning", "stale"],
    ["unavailable_live", "destructive", "unavailable"],
    ["unavailable_stale", "warning", "stale · unavailable"],
    ["unknown", "neutral", "unknown"],
  ] as const)("Should map availability %s to %s and %s", (state, tone, label) => {
    expect(modelAvailabilityTone(state)).toBe(tone);
    expect(modelAvailabilityLabel(state)).toBe(label);
  });

  it.each([
    ["idle", "neutral"],
    ["refreshing", "info"],
    ["succeeded", "success"],
    ["failed", "destructive"],
    ["new-state", "neutral"],
  ] as const)("Should map refresh state %s to %s", (state, tone) => {
    expect(modelRefreshStateTone(state)).toBe(tone);
  });

  it.each([
    ["healthy", "success"],
    ["unhealthy", "destructive"],
    ["unknown", "neutral"],
    [undefined, "neutral"],
  ] as const)("Should map provider health %s to %s", (health, tone) => {
    expect(providerHealthTone(health)).toBe(tone);
  });

  it.each([
    ["active", "success"],
    ["error", "destructive"],
    ["registered", "info"],
    ["enabled", "warning"],
    ["unknown", "neutral"],
    [undefined, "neutral"],
  ] as const)("Should map provider state %s to %s", (state, tone) => {
    expect(providerStateTone(state)).toBe(tone);
  });
});
