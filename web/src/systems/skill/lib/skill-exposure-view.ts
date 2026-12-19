import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/skill";
import type { StatusDotTone } from "@compozy/ui";

import type {
  SkillExposeResult,
  SkillExposurePayload,
  SkillExposureStatus,
  SkillPayload,
} from "../types";

/**
 * Presentation rules for expose links.
 *
 * The four statuses are not decoration: `missing` and `broken` are links
 * CompozyOS created and can repair, while `foreign_conflict` is someone else's
 * file at the same path. Repair affordances follow that ownership line exactly —
 * a foreign entry gets a sentence and nothing else.
 */

export interface SkillExposureView {
  target: string;
  path: string;
  status: SkillExposureStatus;
  /** Plain sentence; the status word alone never carries the meaning. */
  sentence: string;
  tone: StatusDotTone;
  /** True only for links CompozyOS owns and can recreate. */
  repairable: boolean;
  /** True when the link can be removed — never for a foreign entry. */
  removable: boolean;
  /** The path no longer resolves, so it renders struck through. */
  stale: boolean;
}

const statusSentenceForLocale = (locale = getLocale()): Record<SkillExposureStatus, string> => ({
  healthy: m.skill_active({}, { locale }),
  missing: m.skill_the_link_was_deleted({}, { locale }),
  broken: m.skill_the_skills_folder_moved({}, { locale }),
  foreign_conflict: m.skill_another_apps_file_is_there({}, { locale }),
});

const STATUS_TONE: Record<SkillExposureStatus, StatusDotTone> = {
  healthy: "success",
  missing: "destructive",
  broken: "destructive",
  foreign_conflict: "faint",
};

export function exposureSentence(status: SkillExposureStatus, locale = getLocale()) {
  return statusSentenceForLocale(locale)[status];
}
export function toSkillExposureView(exposure: SkillExposurePayload): SkillExposureView {
  const ours = exposure.status !== "foreign_conflict";
  const stale = exposure.status === "missing" || exposure.status === "broken";
  return {
    target: exposure.target,
    path: exposure.path,
    status: exposure.status,
    sentence: exposureSentence(exposure.status),
    tone: STATUS_TONE[exposure.status],
    repairable: exposure.status === "missing" || exposure.status === "broken",
    removable: ours,
    stale,
  };
}

export function skillExposureViews(skill: SkillPayload): SkillExposureView[] {
  return (skill.exposures ?? []).map(toSkillExposureView);
}

/**
 * Bundled skills have no directory to link, and profile-owned skills are not
 * exposable in this release. Both render no expose affordance at all — absent,
 * not disabled, so the surface never offers a dead end.
 */
const INELIGIBLE_SOURCES = new Set(["bundled", "profile", "workspace_profile"]);

export function isSkillExposable(skill: SkillPayload): boolean {
  if (skill.owner_scope === "profile" || skill.owner_scope === "workspace_profile") return false;
  if (INELIGIBLE_SOURCES.has(skill.source)) return false;
  return typeof skill.dir === "string" && skill.dir.trim() !== "";
}

const resultSentenceForLocale = (locale = getLocale()): Record<string, string> => ({
  rolled_back: m.skill_completed_then_undone({}, { locale }),
  expose_not_applied: m.skill_not_applied_because_another_target_failed_preflight({}, { locale }),
  expose_name_conflict: m.skill_a_file_with_this_name_is_already_there({}, { locale }),
  expose_target_disabled: m.skill_that_source_is_turned_off({}, { locale }),
  expose_target_invalid: m.skill_custom_folders_cant_receive_links({}, { locale }),
  expose_link_unsupported: m.skill_this_filesystem_cant_create_the_link({}, { locale }),
  expose_foreign_link: m.skill_that_link_isnt_ours_to_remove({}, { locale }),
  skill_not_exposable: m.skill_this_skill_has_no_folder_of_its_own({}, { locale }),
  profile_skill_not_exposable: m.skill_profile_skills_cant_be_exposed_yet({}, { locale }),
  unsafe_skill_name: m.skill_this_skills_name_cant_be_used_as_a({}, { locale }),
});

export interface SkillExposeResultView {
  target: string;
  ok: boolean;
  /** Plain sentence for the outcome. */
  sentence: string;
  /** The daemon's code, kept verbatim. */
  code: string | null;
  rolledBack: boolean;
}

/**
 * Renders one line per target the operation touched. A target that succeeded
 * and was then compensated is reported as undone rather than quietly dropped.
 */
export function skillExposeResultViews(
  results: readonly SkillExposeResult[],
  locale = getLocale()
): SkillExposeResultView[] {
  return results.map(result => {
    const failure = result.error ?? result.cleanup_error ?? null;
    const code = failure?.code ?? null;
    const rolledBack = code === "rolled_back";
    const sentence =
      code === null
        ? m.skill_done({}, { locale })
        : (resultSentenceForLocale(locale)[code] ??
          failure?.message?.trim() ??
          m.skill_compozyos_couldnt_apply_this({}, { locale }));
    return { target: result.target, ok: result.ok, sentence, code, rolledBack };
  });
}
