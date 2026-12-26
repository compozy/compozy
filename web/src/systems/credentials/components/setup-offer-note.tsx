import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { buttonVariants } from "@compozy/ui";

import type { SetupOffer, SystemCheckName } from "../lib/credential-device";
import { setupOfferText } from "../lib/setup-text";

/** What this page can do about approvals now, with the one link that an unusable address needs. */
export function SetupOfferNote({
  offer,
  check,
  computer,
}: {
  offer: SetupOffer;
  check: SystemCheckName;
  computer: string;
}) {
  const locale = useLocale();
  return (
    <>
      <p className="text-form-input leading-normal text-pretty text-fg-2">
        {setupOfferText(offer, { check, computer, locale })}
      </p>
      {offer.kind === "wrong-address" ? (
        <a
          className={buttonVariants({ className: "self-start", size: "sm", variant: "secondary" })}
          href={offer.url}
        >
          {m.credentials_open_localhost({}, { locale })}
        </a>
      ) : null}
    </>
  );
}
