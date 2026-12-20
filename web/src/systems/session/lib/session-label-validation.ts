import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import {
  SESSION_LABEL_MAX_ACTIVE,
  SESSION_LABEL_MAX_GROUPS,
  SESSION_LABEL_MAX_NAME_LENGTH,
  type SessionLabelGroupPayload,
  type SessionLabelPayload,
} from "./session-labels-types";

/** Client-side draft comparison key (trim + NFC + lowercase). Cross-computer matching uses server `name_key`. */
export function normalizeLabelDraftKey(name: string): string {
  return name.trim().normalize("NFC").toLowerCase();
}

export function unicodeCodePointCount(value: string): number {
  return [...value.trim().normalize("NFC")].length;
}

export function hasControlCharacters(value: string): boolean {
  for (let index = 0; index < value.length; index++) {
    const code = value.charCodeAt(index);
    if (code < 0x20 || code === 0x7f) return true;
  }
  return false;
}

export function validateLabelName(
  name: string,
  peers: readonly { id: string; name: string; name_key?: string }[],
  editingId?: string,
  locale: Locale = getLocale()
): string {
  const trimmed = name.trim();
  if (!trimmed) return m.session_list_enter_a_name({}, { locale });
  if (hasControlCharacters(trimmed))
    return m.session_list_remove_control_characters_from_the_name({}, { locale });
  if (unicodeCodePointCount(trimmed) > SESSION_LABEL_MAX_NAME_LENGTH) {
    return m.session_list_use_value_characters_or_fewer(
      { value: SESSION_LABEL_MAX_NAME_LENGTH },
      { locale }
    );
  }
  const key = normalizeLabelDraftKey(trimmed);
  if (
    peers.some(peer => {
      if (peer.id === editingId) return false;
      const peerKey = peer.name_key ?? normalizeLabelDraftKey(peer.name);
      return peerKey === key;
    })
  ) {
    return m.session_list_that_name_is_already_in_use({}, { locale });
  }
  return "";
}

export function validateLabelColor(color: string, locale: Locale = getLocale()): string {
  return /^#[0-9a-fA-F]{6}$/.test(color.trim())
    ? ""
    : m.session_list_enter_a_six_digit_hex_color({}, { locale });
}

export function validateLabelDraft(
  draft: { id?: string; name: string; color: string },
  activeLabels: readonly SessionLabelPayload[],
  locale: Locale = getLocale()
): string {
  const nameError = validateLabelName(draft.name, activeLabels, draft.id, locale);
  if (nameError) return nameError;
  const colorError = validateLabelColor(draft.color, locale);
  if (colorError) return colorError;
  if (!draft.id && activeLabels.length >= SESSION_LABEL_MAX_ACTIVE) {
    return m.session_list_archive_a_label_before_adding_another_this_profile(
      {
        session_label_max_active: SESSION_LABEL_MAX_ACTIVE,
      },
      { locale }
    );
  }
  return "";
}

export function validateGroupDraft(
  draft: { id?: string; name: string },
  groups: readonly SessionLabelGroupPayload[],
  locale: Locale = getLocale()
): string {
  const nameError = validateLabelName(draft.name, groups, draft.id, locale);
  if (nameError) return nameError;
  if (!draft.id && groups.length >= SESSION_LABEL_MAX_GROUPS) {
    return m.session_list_this_profile_already_has_session_label_max_groups(
      {
        session_label_max_groups: SESSION_LABEL_MAX_GROUPS,
      },
      { locale }
    );
  }
  return "";
}
