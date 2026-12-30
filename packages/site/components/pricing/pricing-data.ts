import * as m from "@compozy/i18n/messages/site_pricing";
import type { Locale } from "@compozy/i18n";
/** Copy and structured data for `/pricing` (ADR-014 §1, `_uiux.md` U11). */
import { BUILTIN_PROVIDER_COUNT } from "@/components/landing/provider-data";

export type BillingInterval = "year" | "month";

export const PRO_UPGRADE_BASE_URL = "https://cloud.compozy.com/billing/upgrade";

export function proUpgradeUrl(interval: BillingInterval): string {
  return `${PRO_UPGRADE_BASE_URL}?interval=${interval}`;
}

export const freeFeatures = (locale: Locale): readonly string[] => [
  m.site_pricing_local_features({}, { locale }),
  m.site_pricing_one_computer({}, { locale }),
  m.site_pricing_local_unlimited({}, { locale }),
  m.site_pricing_own_tools({}, { locale }),
];

export const proFeatures = (locale: Locale): readonly string[] => [
  m.site_pricing_remote_unlimited({}, { locale }),
  m.site_pricing_hosted({}, { locale }),
  m.site_pricing_move({}, { locale }),
  m.site_pricing_mobile({}, { locale }),
  m.site_pricing_webhooks({}, { locale }),
];

export interface ComparisonRow {
  readonly label: string;
  readonly detail?: string;
  readonly href?: string;
  readonly free: string | null;
  readonly pro: string;
  readonly proEmphasis?: boolean;
}

export interface ComparisonGroup {
  readonly id: string;
  readonly title: string;
  readonly rows: readonly ComparisonRow[];
}

export const comparisonGroups = (locale: Locale): readonly ComparisonGroup[] => [
  {
    id: "local",
    title: m.site_pricing_runtime({}, { locale }),
    rows: [
      {
        label: m.site_pricing_sessions({}, { locale }),
        free: m.site_pricing_included({}, { locale }),
        pro: m.site_pricing_included({}, { locale }),
      },
      {
        label: m.site_pricing_projects({}, { locale }),
        free: m.site_pricing_unlimited({}, { locale }),
        pro: m.site_pricing_unlimited({}, { locale }),
      },
      {
        label: m.site_pricing_agent_keys({}, { locale }),
        detail: m.site_pricing_integrations({}, { locale }),
        free: m.site_pricing_bring({}, { locale }),
        pro: m.site_pricing_bring({}, { locale }),
      },
      {
        label: m.site_pricing_open_source({}, { locale }),
        free: m.site_pricing_included({}, { locale }),
        pro: m.site_pricing_included({}, { locale }),
      },
    ],
  },
  {
    id: "remote",
    title: m.site_pricing_remote({}, { locale }),
    rows: [
      {
        label: m.site_pricing_lan({}, { locale }),
        free: m.site_pricing_single({}, { locale }),
        pro: m.site_pricing_unlimited({}, { locale }),
        proEmphasis: true,
      },
      {
        label: m.site_pricing_route({}, { locale }),
        detail: m.site_pricing_network({}, { locale }),
        href: "/docs/computers",
        free: null,
        pro: m.site_pricing_ten({}, { locale }),
        proEmphasis: true,
      },
      {
        label: m.site_pricing_move({}, { locale }),
        free: null,
        pro: m.site_pricing_included({}, { locale }),
        proEmphasis: true,
      },
      {
        label: m.site_pricing_mobile({}, { locale }),
        detail: m.site_pricing_mobile_detail({}, { locale }),
        free: null,
        pro: m.site_pricing_included({}, { locale }),
        proEmphasis: true,
      },
      {
        label: m.site_pricing_webhooks({}, { locale }),
        detail: m.site_pricing_webhooks_detail({}, { locale }),
        free: null,
        pro: m.site_pricing_included({}, { locale }),
        proEmphasis: true,
      },
      {
        label: m.site_pricing_balance({}, { locale }),
        free: m.site_pricing_included({}, { locale }),
        pro: m.site_pricing_included({}, { locale }),
      },
    ],
  },
  {
    id: "account",
    title: m.site_pricing_account({}, { locale }),
    rows: [
      {
        label: m.site_pricing_data({}, { locale }),
        free: m.site_pricing_private({}, { locale }),
        pro: m.site_pricing_private({}, { locale }),
      },
      {
        label: m.site_pricing_offline({}, { locale }),
        free: m.site_pricing_included({}, { locale }),
        pro: m.site_pricing_included({}, { locale }),
      },
      {
        label: m.site_pricing_billing({}, { locale }),
        href: "/docs/account/billing",
        free: m.site_pricing_no_card({}, { locale }),
        pro: m.site_pricing_full_refund({}, { locale }),
      },
    ],
  },
];

export interface PricingFaqItem {
  readonly id: string;
  readonly question: string;
  readonly answer: readonly string[];
  readonly link?: { readonly label: string; readonly href: string };
}

export const pricingFaq = (locale: Locale): readonly PricingFaqItem[] => [
  {
    id: "why-sign-in",
    question: m.site_pricing_sign_in_question({}, { locale }),
    answer: [
      m.site_pricing_sign_in_reason({}, { locale }),
      m.site_pricing_sign_in_offline({}, { locale }),
    ],
    link: { label: m.site_pricing_sign_in_link({}, { locale }), href: "/docs/account/sign-in" },
  },
  {
    id: "what-stays-free",
    question: m.site_pricing_free_question({}, { locale }),
    answer: [m.site_pricing_free_local({}, { locale }), m.site_pricing_free_remote({}, { locale })],
  },
  {
    id: "when-pro-ends",
    question: m.site_pricing_expires_question({}, { locale }),
    answer: [
      m.site_pricing_expires_routes({}, { locale }),
      m.site_pricing_expires_computers({}, { locale }),
    ],
  },
  {
    id: "refunds",
    question: m.site_pricing_refund_question({}, { locale }),
    answer: [
      m.site_pricing_refund_request({}, { locale }),
      m.site_pricing_refund_limit({}, { locale }),
    ],
    link: { label: m.site_pricing_refund_link({}, { locale }), href: "/legal/refunds" },
  },
  {
    id: "cancel",
    question: m.site_pricing_cancel_question({}, { locale }),
    answer: [
      m.site_pricing_cancel_manage({}, { locale }),
      m.site_pricing_cancel_delete({}, { locale }),
    ],
  },
  {
    id: "code-privacy",
    question: m.site_pricing_privacy_question({}, { locale }),
    answer: [
      m.site_pricing_privacy_data({}, { locale }),
      m.site_pricing_privacy_cloud({}, { locale }),
    ],
  },
  {
    id: "agent-subscriptions",
    question: m.site_pricing_agents_question({}, { locale }),
    answer: [
      m.site_pricing_agents_own(
        { count: BUILTIN_PROVIDER_COUNT.toLocaleString(locale) },
        { locale }
      ),
      m.site_pricing_agents_stay({}, { locale }),
    ],
    link: {
      label: m.site_pricing_agents_link({}, { locale }),
      href: "/docs/agents/providers",
    },
  },
  {
    id: "billing-options",
    question: m.site_pricing_store_question({}, { locale }),
    answer: [m.site_pricing_store_web({}, { locale }), m.site_pricing_store_mobile({}, { locale })],
    link: {
      label: m.site_pricing_store_link({}, { locale }),
      href: "/docs/account/billing",
    },
  },
];
