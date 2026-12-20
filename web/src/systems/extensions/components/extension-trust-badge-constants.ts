import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extensions";
export const EXTENSION_DEV_LABEL = "dev";
export const EXTENSION_OVERRIDES_PUBLISHED_LABEL = (locale = getLocale()) =>
  m.extensions_overrides_published({}, { locale });
export const EXTENSION_DIGEST_MATCHED_LABEL = (locale = getLocale()) =>
  m.extensions_digest_matched({}, { locale });
export const EXTENSION_CHECKSUM_VERIFIED_LABEL = (locale = getLocale()) =>
  m.extensions_checksum_verified({}, { locale });
export const EXTENSION_AGENT_PLUGIN_FORMAT = "agent-plugin";
export const EXTENSION_AGENT_PLUGIN_LABEL = (locale = getLocale()) =>
  m.extensions_agent_plugin({}, { locale });
