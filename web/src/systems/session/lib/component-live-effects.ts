// Effects of a live transcript frame. The daemon admits only `toast`, `copy`, and `open_url`
// for transcript frames, so other effects are ignored here.

import type { components } from "@compozy/client";

import { notifyUser, type UserFeedbackTone } from "@/lib/user-feedback";

type LiveEffect = components["schemas"]["Effect"];

/** Runs one frame effect. It never throws: a failed effect still counts as handled. */
export async function runComponentLiveEffect(effect: LiveEffect): Promise<void> {
  try {
    if (effect.toast) {
      notifyUser({ message: effect.toast.message, tone: toastTone(effect.toast.tone) });
    } else if (effect.copy) {
      await navigator.clipboard.writeText(effect.copy.content);
    } else if (effect.open_url && isHttpsURL(effect.open_url.url)) {
      window.open(effect.open_url.url, "_blank", "noopener,noreferrer");
    }
  } catch (error) {
    console.warn("Live component effect failed", { effect_id: effect.id, error });
  }
}

function toastTone(tone: string | undefined): UserFeedbackTone {
  return tone === "success" || tone === "warning" || tone === "error" ? tone : "info";
}

function isHttpsURL(value: string): boolean {
  try {
    return new URL(value).protocol === "https:";
  } catch {
    return false;
  }
}
