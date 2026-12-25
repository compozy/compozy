import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { ExternalLink, Sparkles } from "@compozy/ui/icons";

import { Button, Pill, buttonVariants } from "@compozy/ui";

import type { AccountStateFixture } from "@/systems/computers/mocks/remote-computers-types";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

import { COMPOZY_SUPPORT_MAILTO, subscriptionStoreName } from "../lib/account-view";
import { PlanUsageMeter } from "./plan-usage-meter";

function formatDateLabel(iso: string | null, locale: Locale): string | null {
  if (!iso) return null;
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return null;
  return date.toLocaleDateString(locale, {
    month: "short",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });
}

export interface AccountPlanSectionProps {
  account: AccountStateFixture;
  downgradedNeedsProCount?: number;
  isOpeningBillingPortal?: boolean;
  onUpgrade?: () => void;
  onManageBilling?: () => void;
}

/**
 * Plan and usage block for Settings → Account (`_uiux.md` U3, US-002, US-004):
 * - Free: Upgrade CTA (plus Manage billing for former subscribers)
 * - Pro (Stripe): Manage billing (plus Resubscribe when ending; omitted when paymentIssue banner owns it)
 * - Pro (Complimentary): `Pro · complimentary until <date>` with Manage billing absent
 * - Downgraded: stacked active / needs Pro usage meter
 */
export function AccountPlanSection({
  account,
  downgradedNeedsProCount = 0,
  isOpeningBillingPortal = false,
  onUpgrade,
  onManageBilling,
}: AccountPlanSectionProps) {
  const locale = useLocale();

  const renewsLabel = formatDateLabel(account.renewsAt, locale);
  const endsLabel = formatDateLabel(account.endsAt, locale);
  const isComplimentary = account.plan === "pro" && account.subscriptionSource === "complimentary";
  const store = account.plan === "pro" ? subscriptionStoreName(account.subscriptionSource) : null;
  const hostedAtCap =
    account.plan === "pro" &&
    account.cloudRoutesLimit > 0 &&
    account.cloudRoutesUsed >= account.cloudRoutesLimit;

  const description = (() => {
    if (isComplimentary) {
      return endsLabel
        ? m.account_compozy_pro_complimentary_until_ends_label(
            { ends_label: endsLabel },
            { locale }
          )
        : m.account_compozy_pro_complimentary({}, { locale });
    }
    if (store) {
      if (account.cancelAtPeriodEnd && endsLabel) {
        return m.account_compozy_pro_through_store_ends(
          { store, ends_label: endsLabel },
          { locale }
        );
      }
      return renewsLabel
        ? m.account_compozy_pro_through_store_renews(
            { store, renews_label: renewsLabel },
            { locale }
          )
        : m.account_compozy_pro_through_store({ store }, { locale });
    }
    if (account.plan === "pro" && account.cancelAtPeriodEnd) {
      return endsLabel
        ? m.account_compozy_pro_ends_ends_label_after_that_1({ ends_label: endsLabel }, { locale })
        : m.account_compozy_pro_ends_at_period_end({}, { locale });
    }
    if (account.plan === "pro") {
      return renewsLabel
        ? m.account_compozy_pro_renews_renews_label({ renews_label: renewsLabel }, { locale })
        : "Compozy Pro";
    }
    if (account.formerSubscriber || downgradedNeedsProCount > 0) {
      return m.account_free_plan({}, { locale });
    }
    return m.account_everything_on_this_computer_stays_free_pro_adds({}, { locale });
  })();

  const headerAction = (() => {
    if (account.plan === "pro") {
      // A store subscription is managed in its store. The Stripe portal cannot open it.
      if (isComplimentary || store || account.paymentIssue) {
        return undefined;
      }
      if (!onManageBilling && !(account.cancelAtPeriodEnd && onUpgrade)) {
        return undefined;
      }
      return (
        <div className="flex flex-wrap items-center gap-2">
          {account.cancelAtPeriodEnd && onUpgrade ? (
            <Button onClick={onUpgrade} size="sm" type="button" variant="default">
              <Sparkles aria-hidden="true" />
              {m.account_resubscribe({}, { locale })}
            </Button>
          ) : null}
          {onManageBilling ? (
            <Button
              disabled={isOpeningBillingPortal}
              onClick={onManageBilling}
              size="sm"
              type="button"
              variant="secondary"
            >
              <ExternalLink aria-hidden="true" />
              {m.account_manage_billing({}, { locale })}
            </Button>
          ) : null}
        </div>
      );
    }

    if (!onUpgrade && !(account.formerSubscriber && onManageBilling)) {
      return undefined;
    }

    return (
      <div className="flex flex-wrap items-center gap-2">
        {account.formerSubscriber && onManageBilling ? (
          <Button
            disabled={isOpeningBillingPortal}
            onClick={onManageBilling}
            size="sm"
            type="button"
            variant="ghost"
          >
            <ExternalLink aria-hidden="true" />
            {m.account_manage_billing({}, { locale })}
          </Button>
        ) : null}
        {onUpgrade ? (
          <Button onClick={onUpgrade} size="sm" type="button">
            <Sparkles aria-hidden="true" />
            {m.account_upgrade({}, { locale })}
          </Button>
        ) : null}
      </div>
    );
  })();

  return (
    <SettingsGroup
      action={headerAction}
      data-testid="account-plan"
      description={description}
      title={
        account.plan === "pro" && account.cancelAtPeriodEnd ? (
          <span className="inline-flex flex-wrap items-center gap-2">
            <span>{m.account_plan({}, { locale })}</span>
            <Pill size="xs" tone="warning">
              {m.account_ending({}, { locale })}
            </Pill>
          </span>
        ) : (
          m.account_plan({}, { locale })
        )
      }
    >
      <div className="flex flex-col divide-y divide-line-soft">
        <div className="px-4 py-3.5">
          <PlanUsageMeter
            label={m.account_remote_computers({}, { locale })}
            limit={account.remoteComputersLimit}
            needsProCount={downgradedNeedsProCount}
            unitLabel={m.account_remote_computers_9({}, { locale })}
            used={account.remoteComputersUsed}
          />
        </div>

        <div className="flex flex-col gap-2 px-4 py-3.5">
          <PlanUsageMeter
            action={
              hostedAtCap ? (
                <a
                  className={buttonVariants({ size: "xs", variant: "outline" })}
                  href={COMPOZY_SUPPORT_MAILTO}
                >
                  {m.account_contact_support({}, { locale })}
                </a>
              ) : undefined
            }
            label={m.account_hosted_routes({}, { locale })}
            limit={account.cloudRoutesLimit}
            lockedLabel={m.account_part_of_pro({}, { locale })}
            unitLabel={m.account_hosted_routes_9({}, { locale })}
            used={account.cloudRoutesUsed}
          />
          {hostedAtCap ? (
            <p className="text-meta text-muted-foreground">
              {m.account_pro_includes_10_computers_on_the_hosted_route({}, { locale })}
            </p>
          ) : null}
        </div>
      </div>
    </SettingsGroup>
  );
}
