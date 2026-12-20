import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import type { SettingsMCPServerEntry, SettingsMCPServerRequest } from "../types";

export interface MCPOverridePair {
  key: string;
  value: string;
}
export interface MCPOverrideDraft {
  env: MCPOverridePair[];
  headers: MCPOverridePair[];
  url: string;
}
export interface MCPOverrideErrors {
  env?: Record<number, string>;
  headers?: Record<number, string>;
  url?: string;
}

export function toMCPOverrideDraft(entry: SettingsMCPServerEntry): MCPOverrideDraft {
  const pairs = (values: Record<string, string> | undefined) =>
    Object.entries(values ?? {}).map(([key, value]) => ({ key, value }));
  return {
    env: pairs(entry.override?.env),
    headers: pairs(entry.override?.headers),
    url: entry.override?.url ?? "",
  };
}

export function toMCPOverrideRequest(
  name: string,
  draft: MCPOverrideDraft
): SettingsMCPServerRequest {
  const values = (pairs: MCPOverridePair[]) =>
    Object.fromEntries(
      pairs.flatMap(pair => (pair.key.trim() ? [[pair.key.trim(), pair.value]] : []))
    );
  return {
    server: { name, env: values(draft.env), headers: values(draft.headers), url: draft.url.trim() },
  };
}

export function validateMCPOverride(
  draft: MCPOverrideDraft,
  transport: string,
  locale: Locale = getLocale()
) {
  const errors: MCPOverrideErrors = {};
  for (const field of ["env", "headers"] as const) {
    const rows: Record<number, string> = {};
    const names = new Set<string>();
    draft[field].forEach((pair, index) => {
      const key = pair.key.trim();
      if (!key && !pair.value) return;
      const identity = field === "headers" ? key.toLowerCase() : key;
      if (!key) rows[index] = m.settings_mcp_name_is_required({}, { locale });
      else if (names.has(identity)) rows[index] = m.settings_mcp_duplicate_name({}, { locale });
      else if (field === "env" && !/^[A-Za-z_][A-Za-z0-9_]*$/.test(key))
        rows[index] = m.settings_mcp_invalid_environment_name({}, { locale });
      else if (field === "headers" && !/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(key))
        rows[index] = m.settings_mcp_invalid_header_name({}, { locale });
      else if (pair.value.includes("\0") || (field === "headers" && /[\r\n]/.test(pair.value)))
        rows[index] = m.settings_mcp_invalid_value({}, { locale });
      else if (new TextEncoder().encode(pair.value).length > 8192)
        rows[index] = m.settings_mcp_too_long_max_8_kb({}, { locale });
      else if ((transport === "stdio") !== (field === "env"))
        rows[index] = m.settings_mcp_unsupported_for_this_transport({}, { locale });
      names.add(identity);
    });
    if (Object.keys(rows).length) errors[field] = rows;
  }
  if (draft.url.trim()) {
    try {
      const url = new URL(draft.url.trim());
      if (
        transport === "stdio" ||
        !["http:", "https:"].includes(url.protocol) ||
        url.username ||
        url.password
      ) {
        errors.url = m.settings_mcp_use_an_http_or_https_url_without_credentials({}, { locale });
      }
    } catch {
      errors.url = m.settings_mcp_enter_a_valid_url({}, { locale });
    }
  }
  return { valid: Object.keys(errors).length === 0, errors };
}
