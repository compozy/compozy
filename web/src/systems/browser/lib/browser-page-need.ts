import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import type { BrowserTab } from "../types";

/** What a page needs from the operator, the most urgent first. */
const PAGE_NEEDS = ["sign_in", "dialog", "file"] as const;
export type BrowserPageNeed = (typeof PAGE_NEEDS)[number];

export function usedByAgent({ control, use, origin }: BrowserTab) {
  return (
    control.owner.startsWith("agent:") ||
    Boolean(use.acting?.length || use.waiting?.length) ||
    origin?.creator_kind === "agent"
  );
}

/**
 * Why a page waits for the operator. A dialog or a file chooser counts only on a page that an agent
 * used: the operator already sees the ones that they cause.
 */
export function browserPageNeed(tab: BrowserTab): BrowserPageNeed | undefined {
  if (tab.control.login_req_id) return "sign_in";
  if (tab.control.owner.startsWith("human:") || !usedByAgent(tab)) return undefined;
  if (tab.pending_dialog) return "dialog";
  return tab.pending_file_choosers?.length ? "file" : undefined;
}

/** Each need of a set of pages one time, the most urgent first. */
export function browserPageNeeds(
  needs: readonly (BrowserPageNeed | undefined)[]
): BrowserPageNeed[] {
  return PAGE_NEEDS.filter(need => needs.includes(need));
}

export function browserNeedText(need: BrowserPageNeed, locale: Locale = getLocale()) {
  if (need === "dialog") return m.browser_need_dialog({}, { locale });
  if (need === "file") return m.browser_need_file({}, { locale });
  return m.browser_need_sign_in({}, { locale });
}
