import { useQuery } from "@tanstack/react-query";
import type { BrowserViewport } from "@/systems/browser";
import { browserConfigOptions } from "@/routes/_app/settings/-browser-settings-api";

const engines: Record<string, string> = {
  duckduckgo: "https://duckduckgo.com/?q=%s",
  bing: "https://www.bing.com/search?q=%s",
  google: "https://www.google.com/search?q=%s",
  brave: "https://search.brave.com/search?q=%s",
  kagi: "https://kagi.com/search?q=%s",
};
function searchUrl(engine: unknown, custom: unknown) {
  if (typeof engine !== "string") return;
  if (engine !== "custom") return Object.hasOwn(engines, engine) ? engines[engine] : undefined;
  if (typeof custom !== "string" || !custom.includes("%s") || !URL.canParse(custom)) return;
  const url = new URL(custom);
  if (["https:", "http:"].includes(url.protocol) && !url.username && !url.password) return custom;
}
function viewport(value: unknown): BrowserViewport | undefined {
  if (typeof value !== "string") return;
  if (value === "fill") return { mode: "fill", width: 0, height: 0 };
  if (/^preset:[a-z0-9-]+$/.test(value))
    return { mode: "preset", preset_id: value.slice(7), width: 0, height: 0 };
  const match = /^(\d+)x(\d+)$/.exec(value);
  if (!match) return;
  const width = Number(match[1]);
  const height = Number(match[2]);
  if ([width, height].every(n => n >= 100 && n <= 4096)) return { mode: "freeform", width, height };
}

export function useBrowserWindowPreferences(computerId: string, enabled: boolean) {
  const { data } = useQuery({ ...browserConfigOptions(computerId), enabled });
  const config = data?.config;
  const value = config && "browser" in config ? config.browser : undefined;
  if (!value || typeof value !== "object") return {};
  const settings: Record<string, unknown> = { ...value };
  const zoom = settings.default_zoom;
  const appearance = settings.default_appearance;
  return {
    defaultZoom:
      typeof zoom === "number" && zoom >= 0.25 && zoom <= 5 ? Math.round(zoom * 100) : undefined,
    defaultRuntime:
      typeof settings.default_runtime === "string" ? settings.default_runtime : undefined,
    defaultViewport: viewport(settings.default_viewport),
    defaultAppearance:
      typeof appearance === "string"
        ? appearance.charAt(0).toUpperCase() + appearance.slice(1)
        : undefined,
    searchUrl: searchUrl(settings.search_engine, settings.custom_search_url),
  };
}
