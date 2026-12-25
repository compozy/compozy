import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import type { PillTone } from "@compozy/ui";

const MODEL_AVAILABILITY_LABELS = (locale: Locale): Record<string, string> => ({
  get available_live() {
    return m.web_core_model_available_live({}, { locale });
  },
  get available_stale() {
    return m.web_core_model_available_stale({}, { locale });
  },
  get unavailable_live() {
    return m.web_core_model_unavailable_live({}, { locale });
  },
  get unavailable_stale() {
    return m.web_core_stale_unavailable({}, { locale });
  },
  get unknown() {
    return m.web_core_model_unknown({}, { locale });
  },
});

const MODEL_AVAILABILITY_TONES: Record<string, PillTone> = {
  available_live: "success",
  available_stale: "warning",
  unavailable_live: "destructive",
  unavailable_stale: "warning",
  unknown: "neutral",
};

const MODEL_REFRESH_STATE_TONES: Record<string, PillTone> = {
  idle: "neutral",
  refreshing: "info",
  succeeded: "success",
  failed: "destructive",
};

const PROVIDER_HEALTH_TONES: Record<string, PillTone> = {
  healthy: "success",
  unhealthy: "destructive",
};

const PROVIDER_STATE_TONES: Record<string, PillTone> = {
  active: "success",
  error: "destructive",
  registered: "info",
  enabled: "warning",
};

function modelAvailabilityLabel(state: string, locale: Locale = getLocale()): string {
  return MODEL_AVAILABILITY_LABELS(locale)[state] ?? state;
}

function modelAvailabilityTone(state: string): PillTone {
  return MODEL_AVAILABILITY_TONES[state] ?? "neutral";
}

function modelRefreshStateTone(state: string): PillTone {
  return MODEL_REFRESH_STATE_TONES[state] ?? "neutral";
}

function providerHealthTone(health?: string): PillTone {
  return health ? (PROVIDER_HEALTH_TONES[health] ?? "neutral") : "neutral";
}

function providerStateTone(state?: string): PillTone {
  return state ? (PROVIDER_STATE_TONES[state] ?? "neutral") : "neutral";
}

export {
  modelAvailabilityLabel,
  modelAvailabilityTone,
  modelRefreshStateTone,
  providerHealthTone,
  providerStateTone,
};
