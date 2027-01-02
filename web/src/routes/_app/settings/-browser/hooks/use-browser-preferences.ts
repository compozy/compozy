import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { browserKeys } from "@/systems/browser";
import { useSettingsSaveBarState, withoutDesktopAppKeys } from "@/systems/settings";
import {
  browserConfigOptions,
  BrowserSettingsError,
  saveBrowserConfig,
  type BrowserScope,
  type GeneralSettings,
} from "../../-browser-settings-api";
import { timesAreInvalid } from "../lib/browser-times";

const browserBlock = z.object({
  default_runtime: z.string(),
  link_target: z.string(),
  terminal_open: z.boolean(),
  search_engine: z.string(),
  custom_search_url: z.string().optional(),
  default_viewport: z.string(),
  default_zoom: z.number(),
  default_appearance: z.string(),
  journal_retention_days: z.number(),
  cookie_import_enabled: z.boolean(),
  idle_tab_timeout: z.string().nullish(),
  finished_tab_timeout: z.string().nullish(),
  human_control_timeout: z.string().nullish(),
  remote: z.object({
    enabled: z.boolean(),
    max_fps: z.number(),
    max_quality: z.number(),
    max_width: z.number(),
  }),
});

export type Preferences = z.infer<typeof browserBlock>;

export const limits = [
  {
    key: "max_fps",
    name: m.web_routes_frame_rate,
    unit: "fps",
    min: 1,
    max: 30,
  },
  {
    key: "max_quality",
    name: m.web_routes_jpeg_quality,
    unit: "%",
    min: 10,
    max: 90,
  },
  {
    key: "max_width",
    name: m.web_routes_maximum_width,
    unit: "px",
    min: 320,
    max: 2560,
  },
] as const;

export function validSearch(template: string) {
  if (!template.includes("%s")) return false;
  try {
    const url = new URL(template.replaceAll("%s", "query"));
    return ["https:", "http:"].includes(url.protocol) && !url.username && !url.password;
  } catch {
    return false;
  }
}

export function validViewport(value: string) {
  if (value === "fill" || /^preset:[a-z0-9]+(-[a-z0-9]+)*$/.test(value)) return true;
  return (
    /^\d+x\d+$/.test(value) &&
    value.split("x").every(part => Number(part) >= 100 && Number(part) <= 4096)
  );
}

export function inRange(value: number, min: number, max = Number.MAX_SAFE_INTEGER) {
  return Number.isSafeInteger(value) && value >= min && value <= max;
}

function invalidPreferences(value: Preferences, saved: Preferences | undefined) {
  return (
    timesAreInvalid(value, saved) ||
    (value.search_engine === "custom" && !validSearch(value.custom_search_url ?? "")) ||
    !validViewport(value.default_viewport) ||
    !inRange(value.journal_retention_days, 1) ||
    limits.some(({ key, min, max }) => !inRange(value.remote[key], min, max))
  );
}

interface Draft {
  base: GeneralSettings;
  value: Preferences;
  reapply?: boolean;
}

export function useBrowserPreferences(scope: BrowserScope) {
  const { computerId } = scope;
  const locale = useLocale();

  const client = useQueryClient();
  const options = browserConfigOptions(computerId);
  const query = useQuery(options);
  const base = query.data;
  const parsed = browserBlock.safeParse(
    base && "browser" in base.config ? base.config.browser : undefined
  );
  const [draft, setDraft] = useState<Draft | null>(null);
  const value = draft?.value ?? parsed.data;
  const save = useMutation({
    mutationFn: async (input: Draft) => {
      const current = input.reapply
        ? await client.fetchQuery({ ...options, staleTime: 0 })
        : input.base;
      const existing = current.config;
      const previous =
        "browser" in existing && existing.browser && typeof existing.browser === "object"
          ? existing.browser
          : {};
      if (!browserBlock.safeParse(previous).success)
        throw new Error(m.web_routes_reload_the_current_browser_preferences({}, { locale }));
      const browser = { ...previous, ...input.value };
      const config = {
        ...withoutDesktopAppKeys(existing),
        browser: { ...browser, custom_search_url: browser.custom_search_url ?? "" },
      };
      return saveBrowserConfig(computerId, { config, expected_revision: current.revision });
    },
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: options.queryKey });
      // The login import has an off state that follows these preferences.
      void client.invalidateQueries({ queryKey: browserKeys.loginImport(scope) });
      setDraft(null);
    },
  });
  const reset = () => {
    setDraft(null);
    save.reset();
  };
  const invalid = !!value && invalidPreferences(value, parsed.data);
  const state = useSettingsSaveBarState({
    isDirty: !!draft,
    isInvalid: invalid,
    isSaving: save.isPending,
    isConflict: save.error instanceof BrowserSettingsError && save.error.status === 409,
    error: save.error?.message,
    warnings: save.data?.warnings,
    lastAppliedLabel: save.data?.restart_required
      ? m.web_routes_saved_restart_required({}, { locale })
      : undefined,
  });
  const update = (patch: Partial<Preferences>) => {
    if (!value || !base || save.isPending) return;
    save.reset();
    const next = { ...value, ...patch };
    setDraft(
      JSON.stringify(next) === JSON.stringify(parsed.data)
        ? null
        : { base: draft?.base ?? base, value: next }
    );
  };
  return {
    query,
    fields: value && { value, saved: parsed.data, update, disabled: save.isPending },
    saveBar: {
      state,
      onReset: reset,
      onReload: () => {
        reset();
        void query.refetch();
      },
      onReapply: () => {
        if (draft && !invalid) save.mutate({ ...draft, reapply: true });
      },
      onSave: () => {
        if (draft && !invalid) save.mutate(draft);
      },
    },
  };
}
