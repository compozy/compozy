import type { Locale } from "@compozy/i18n";
import * as llm from "@compozy/i18n/messages/site_llm";
import * as m from "@compozy/i18n/messages/site_pricing";
import {
  comparisonGroups,
  freeFeatures,
  pricingFaq,
  proFeatures,
  proUpgradeUrl,
} from "@/components/pricing/pricing-data";
import { localizedSitePath } from "@/lib/llm-docs-order";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";

const TABLE_PIPE_PATTERN = /\|/g;
const TABLE_WHITESPACE_PATTERN = /\s+/g;

function escapeTableCell(value: string): string {
  return value.replace(TABLE_PIPE_PATTERN, "\\|").replace(TABLE_WHITESPACE_PATTERN, " ").trim();
}

/** Compact pricing summary for inclusion at the top of `llms-full.txt`. */
export function buildPricingSummaryLines(locale: Locale): string[] {
  const pricingUrl = absoluteUrl(sitePath(canonicalPath("/pricing"), locale));
  const pricingMdUrl = absoluteUrl(localizedSitePath("/pricing.md", locale));
  const annual = llm.site_llm_pricing_annual_line(
    {
      discount: m.site_pricing_price_discount({}, { locale }),
      suffix: m.site_pricing_monthly_annual({}, { locale }),
      year: m.site_pricing_price_year({}, { locale }),
      save: m.site_pricing_save({}, { locale }),
    },
    { locale }
  );
  const monthly = llm.site_llm_pricing_monthly_line(
    {
      price: m.site_pricing_price_month({}, { locale }),
      suffix: m.site_pricing_monthly({}, { locale }),
    },
    { locale }
  );

  return [
    `## ${llm.site_llm_pricing_heading({}, { locale })}`,
    "",
    m.site_pricing_intro({}, { locale }),
    "",
    `- **Free**: ${m.site_pricing_price_free({}, { locale })} ${m.site_pricing_forever({}, { locale })} — ${m.site_pricing_free_summary({}, { locale })} ${m.site_pricing_credit({}, { locale })}`,
    `- **Compozy Pro**: ${annual}; ${monthly} — ${m.site_pricing_pro_summary({}, { locale })}`,
    `- ${m.site_pricing_tax({}, { locale })} ${m.site_pricing_promotion({}, { locale })}`,
    `- URL: ${pricingUrl} (${pricingMdUrl})`,
  ];
}

/** Complete machine-readable pricing specification served at `/pricing.md` and `/pt-BR/pricing.md`. */
export function buildPricingMarkdown(locale: Locale): string {
  const pricingUrl = absoluteUrl(sitePath(canonicalPath("/pricing"), locale));
  const downloadUrl = absoluteUrl(sitePath(canonicalPath("/download"), locale));
  const refundsUrl = absoluteUrl(sitePath(canonicalPath("/legal/refunds"), locale));
  const excluded = m.site_pricing_excluded({}, { locale });

  const annualLine = llm.site_llm_pricing_annual_line(
    {
      discount: m.site_pricing_price_discount({}, { locale }),
      suffix: m.site_pricing_monthly_annual({}, { locale }),
      year: m.site_pricing_price_year({}, { locale }),
      save: m.site_pricing_save({}, { locale }),
    },
    { locale }
  );
  const monthlyLine = llm.site_llm_pricing_monthly_line(
    {
      price: m.site_pricing_price_month({}, { locale }),
      suffix: m.site_pricing_monthly({}, { locale }),
    },
    { locale }
  );

  const lines: string[] = [
    `# ${llm.site_llm_pricing_heading({}, { locale })}`,
    `URL: ${pricingUrl}`,
    "",
    `> ${m.site_pricing_intro({}, { locale })}`,
    "",
    "## Free",
    "",
    `- ${m.site_pricing_price_free({}, { locale })} ${m.site_pricing_forever({}, { locale })}`,
    `- ${m.site_pricing_credit({}, { locale })}`,
    `- ${m.site_pricing_free_summary({}, { locale })}`,
    `- ${m.site_pricing_download({}, { locale })}: ${downloadUrl}`,
    "",
    ...freeFeatures(locale).map(feature => `- ${feature}`),
    "",
    "## Compozy Pro",
    "",
    `- ${annualLine}`,
    `- ${monthlyLine}`,
    `- ${m.site_pricing_pro_summary({}, { locale })}`,
    `- ${llm.site_llm_pricing_checkout({}, { locale })} (${m.site_pricing_year({}, { locale })}): ${proUpgradeUrl("year")}`,
    `- ${llm.site_llm_pricing_checkout({}, { locale })} (${m.site_pricing_month({}, { locale })}): ${proUpgradeUrl("month")}`,
    "",
    m.site_pricing_plus({}, { locale }),
    "",
    ...proFeatures(locale).map(feature => `- ${feature}`),
    "",
    m.site_pricing_tax({}, { locale }),
    m.site_pricing_promotion({}, { locale }),
    `[${m.site_pricing_refund_link({}, { locale })}](${refundsUrl})`,
    "",
    `## ${m.site_pricing_compare({}, { locale })}`,
    "",
    m.site_pricing_compare_intro({}, { locale }),
    "",
  ];

  for (const group of comparisonGroups(locale)) {
    lines.push(
      `### ${group.title}`,
      "",
      `| ${escapeTableCell(m.site_pricing_capability({}, { locale }))} | Free | Pro |`,
      "| --- | --- | --- |"
    );
    for (const row of group.rows) {
      const capability = row.detail ? `${row.label} (${row.detail})` : row.label;
      const freeValue = row.free ?? excluded;
      lines.push(
        `| ${escapeTableCell(capability)} | ${escapeTableCell(freeValue)} | ${escapeTableCell(row.pro)} |`
      );
    }
    lines.push("");
  }

  lines.push(`## ${m.site_pricing_faq({}, { locale })}`, "");
  for (const item of pricingFaq(locale)) {
    lines.push(`### ${item.question}`, "");
    for (const paragraph of item.answer) {
      lines.push(paragraph, "");
    }
    if (item.link) {
      const linkUrl = absoluteUrl(sitePath(canonicalPath(item.link.href), locale));
      lines.push(`[${item.link.label}](${linkUrl})`, "");
    }
  }

  return `${lines.join("\n").trimEnd()}\n`;
}
