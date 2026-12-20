import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/account";

export function accountPlanOptions(locale: Locale) {
  return [
    {
      interval: "year",
      title: m.account_plan_annual_title({}, { locale }),
      price: m.account_plan_annual_price({}, { locale }),
      cadenceDetail: m.account_plan_annual_cadence({}, { locale }),
      badge: m.account_plan_annual_badge({}, { locale }),
    },
    {
      interval: "month",
      badge: undefined,
      title: m.account_plan_monthly_title({}, { locale }),
      price: m.account_plan_monthly_price({}, { locale }),
      cadenceDetail: m.account_plan_monthly_cadence({}, { locale }),
    },
  ] as const;
}

export function accountPlanBenefits(locale: Locale) {
  return [
    {
      id: "computers",
      label: m.account_plan_computers({}, { locale }),
      detail: m.account_plan_computers_detail({}, { locale }),
    },
    {
      id: "hosted-route",
      label: m.account_plan_hosted_route({}, { locale }),
      detail: m.account_plan_hosted_route_detail({}, { locale }),
    },
    {
      id: "phone",
      label: m.account_plan_phone({}, { locale }),
      detail: m.account_plan_phone_detail({}, { locale }),
    },
    {
      id: "webhooks",
      label: m.account_plan_webhooks({}, { locale }),
      detail: m.account_plan_webhooks_detail({}, { locale }),
    },
  ] as const;
}
