import * as m from "@compozy/i18n/messages/profiles";
import { getLocale, type Locale } from "@compozy/i18n";
/**
 * Product language for Profiles.
 *
 * The two sentences below are the locked answers to the two questions operators
 * actually ask — what separates, and whether this is security. They are quoted
 * verbatim by the switcher menu, the Settings page, and the create dialog, so
 * every surface gives the same answer. The UI word for a workspace is
 * "project"; the runtime is "CompozyOS", never "the daemon".
 */
export function profileBoundaryAnswer(locale: Locale = getLocale()) {
  return m.profiles_work_is_separate_per_profile_project_folders_and({}, { locale });
}

export function profileSeparationLine(locale: Locale = getLocale()) {
  return m.profiles_profiles_keep_work_separate_they_are_not_a({}, { locale });
}

export function profileRemoteManagementLine(locale: Locale = getLocale()) {
  return m.profiles_profiles_are_managed_on_the_machine_that_owns({}, { locale });
}

export function profilePermanentLine(locale: Locale = getLocale()) {
  return m.profiles_default_is_permanent_it_cannot_be_renamed_or({}, { locale });
}

/**
 * Messages for the typed refusals in the developer-experience contract.
 *
 * Only the codes a web surface can actually provoke are mapped; anything else
 * falls through to the daemon's own message rather than being guessed at.
 */
const CODE_MESSAGES = (locale: Locale): Record<string, string> => ({
  get profile_name_invalid() {
    return m.profiles_use_letters_numbers_spaces_or_dashes({}, { locale });
  },
  get profile_name_reserved() {
    return m.profiles_that_name_is_reserved_pick_another({}, { locale });
  },
  get profile_permanent() {
    return profilePermanentLine();
  },
  get profile_plan_stale() {
    return m.profiles_something_changed_while_this_was_open_review_the({}, { locale });
  },
  get profile_remote_management_forbidden() {
    return profileRemoteManagementLine();
  },
  get profile_archived() {
    return m.profiles_that_profile_is_archived_unarchive_it_first({}, { locale });
  },
  get profile_not_found() {
    return m.profiles_that_profile_no_longer_exists({}, { locale });
  },
  get profile_unavailable() {
    return m.profiles_that_profile_is_still_finishing_an_earlier_change({}, { locale });
  },
});

/** Inline message for a refusal, preferring our wording only where we have it. */
export function profileErrorMessage(
  code: string,
  fallback: string,
  locale: Locale = getLocale()
): string {
  return CODE_MESSAGES(locale)[code] ?? fallback;
}

export function nameRequiredMessage(locale: Locale = getLocale()) {
  return m.profiles_give_the_profile_a_name({}, { locale });
}

/** "3 items" or "Empty" — the count is data, never prose. */
export function workItemsLabel(count: number, locale: Locale = getLocale()): string {
  if (count === 0) return m.profiles_empty({}, { locale });
  return count === 1
    ? m.profiles_1_item({}, { locale })
    : m.profiles_items({ count: count.toLocaleString(locale) }, { locale });
}

/**
 * The aggregate's own label. It matches the daemon's reserved wording exactly, so
 * the same two words name the state in the switcher, the palette footer, and the
 * lens the runtime reports back.
 */
export function allProfilesLabel(locale: Locale = getLocale()) {
  return m.profiles_all_profiles({}, { locale });
}

/** Appended to an owner tag whose profile has since been archived. */
export function archivedOwnerSuffix(locale: Locale = getLocale()) {
  return m.profiles_archived_4({}, { locale });
}

/**
 * What the destination chip says when it is read rather than seen.
 *
 * The chip renders an arrow and a name, which reads as a bare profile name out of
 * context; spoken, it has to state the relationship the arrow draws.
 */
export function destinationChipLabel(profile: string, locale: Locale = getLocale()): string {
  return m.profiles_will_be_created_in({ profile }, { locale });
}

/** The confirmation after creating something while the aggregate is on. */
export function createdInProfileToast(profile: string, locale: Locale = getLocale()): string {
  return m.profiles_created_in({ profile }, { locale });
}

/** "No sessions in Marketing yet" — a scoped empty list answers "empty for whom". */
export function emptyInProfile(
  plural: string,
  profile: string,
  locale: Locale = getLocale()
): string {
  return m.profiles_no_in_yet({ plural, profile }, { locale });
}

/**
 * The aggregate's empty state.
 *
 * It must not name a profile: the aggregate is bounded by no single one, and
 * naming the create target would tell the operator a list is empty in `default`
 * when what is empty is the machine.
 */
export function emptyAcrossProfiles(plural: string, locale: Locale = getLocale()): string {
  return m.profiles_no_in_any_profile_yet({ plural }, { locale });
}

/** The sentence a listing's empty state should use for the scope it is showing. */
export function emptyForScope(
  plural: string,
  scopeLabel: string | null,
  locale: Locale = getLocale()
): string {
  return scopeLabel === null
    ? emptyAcrossProfiles(plural, locale)
    : emptyInProfile(plural, scopeLabel, locale);
}

/** The deep-link banner: state the owner, then offer the move. */
export function ownedByProfileLine(
  noun: string,
  profile: string,
  locale: Locale = getLocale()
): string {
  return m.profiles_this_belongs_to({ noun, profile }, { locale });
}

export function switchToProfileLabel(profile: string, locale: Locale = getLocale()): string {
  return m.profiles_switch_to({ profile }, { locale });
}
