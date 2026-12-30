import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_compare";
import {
  COMPARE_COLUMNS,
  COMPARE_SOURCES,
  comparedValue,
  comparisonDate,
  comparisonRows,
} from "@/components/landing/content";
import { BUILTIN_PROVIDER_COUNT } from "@/components/landing/provider-data";

export interface DiyLayerRow {
  readonly id: string;
  readonly layer: string;
  readonly diy: string;
  readonly compozy: string;
  readonly docHref: string;
}

export interface OperatingModelRow {
  readonly id: string;
  readonly model: string;
  readonly bestFor: string;
  readonly difference: string;
}

export interface FitPoint {
  readonly id: string;
  readonly text: string;
}

export function diyStackLayers(locale: Locale): readonly DiyLayerRow[] {
  return [
    {
      id: "sessions-worktrees",
      layer: m.site_compare_diy_1_layer({}, { locale }),
      diy: m.site_compare_diy_1_diy({}, { locale }),
      compozy: m.site_compare_diy_1_compozy({}, { locale }),
      docHref: "/docs/worktrees",
    },
    {
      id: "always-on",
      layer: m.site_compare_diy_2_layer({}, { locale }),
      diy: m.site_compare_diy_2_diy({}, { locale }),
      compozy: m.site_compare_diy_2_compozy({}, { locale }),
      docHref: "/docs/agents/always-on",
    },
    {
      id: "loops-automations",
      layer: m.site_compare_diy_3_layer({}, { locale }),
      diy: m.site_compare_diy_3_diy({}, { locale }),
      compozy: m.site_compare_diy_3_compozy({}, { locale }),
      docHref: "/docs/loops",
    },
    {
      id: "permissions-secrets",
      layer: m.site_compare_diy_4_layer({}, { locale }),
      diy: m.site_compare_diy_4_diy({}, { locale }),
      compozy: m.site_compare_diy_4_compozy({}, { locale }),
      docHref: "/docs/sessions/permissions",
    },
    {
      id: "remote-computers",
      layer: m.site_compare_diy_5_layer({}, { locale }),
      diy: m.site_compare_diy_5_diy({}, { locale }),
      compozy: m.site_compare_diy_5_compozy({}, { locale }),
      docHref: "/docs/computers",
    },
    {
      id: "extensions-mcp",
      layer: m.site_compare_diy_6_layer({}, { locale }),
      diy: m.site_compare_diy_6_diy({}, { locale }),
      compozy: m.site_compare_diy_6_compozy({}, { locale }),
      docHref: "/docs/extensions",
    },
  ];
}

export function operatingModels(locale: Locale): readonly OperatingModelRow[] {
  return [
    {
      id: "assistant",
      model: m.site_compare_m1_name({}, { locale }),
      bestFor: m.site_compare_m1_best({}, { locale }),
      difference: m.site_compare_m1_diff({}, { locale }),
    },
    {
      id: "gateway",
      model: m.site_compare_m2_name({}, { locale }),
      bestFor: m.site_compare_m2_best({}, { locale }),
      difference: m.site_compare_m2_diff({}, { locale }),
    },
    {
      id: "framework",
      model: m.site_compare_m3_name({}, { locale }),
      bestFor: m.site_compare_m3_best({}, { locale }),
      difference: m.site_compare_m3_diff({}, { locale }),
    },
    {
      id: "mcp",
      model: m.site_compare_m4_name({}, { locale }),
      bestFor: m.site_compare_m4_best({}, { locale }),
      difference: m.site_compare_m4_diff({}, { locale }),
    },
    {
      id: "agent-os",
      model: m.site_compare_m5_name({}, { locale }),
      bestFor: m.site_compare_m5_best({}, { locale }),
      difference: m.site_compare_m5_diff({ count: String(BUILTIN_PROVIDER_COUNT) }, { locale }),
    },
  ];
}

export function goodFitPoints(locale: Locale): readonly FitPoint[] {
  return [
    { id: "y1", text: m.site_compare_fit_yes_1({}, { locale }) },
    { id: "y2", text: m.site_compare_fit_yes_2({}, { locale }) },
    { id: "y3", text: m.site_compare_fit_yes_3({}, { locale }) },
    { id: "y4", text: m.site_compare_fit_yes_4({}, { locale }) },
  ];
}

export function otherLanePoints(locale: Locale): readonly FitPoint[] {
  return [
    { id: "n1", text: m.site_compare_fit_no_1({}, { locale }) },
    { id: "n2", text: m.site_compare_fit_no_2({}, { locale }) },
    { id: "n3", text: m.site_compare_fit_no_3({}, { locale }) },
    { id: "n4", text: m.site_compare_fit_no_4({}, { locale }) },
  ];
}

export {
  BUILTIN_PROVIDER_COUNT,
  COMPARE_COLUMNS,
  COMPARE_SOURCES,
  comparedValue,
  comparisonDate,
  comparisonRows,
};
