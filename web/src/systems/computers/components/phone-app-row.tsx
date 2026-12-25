import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { buttonVariants } from "@compozy/ui";
import { ExternalLink } from "@compozy/ui/icons";

import { SettingRow } from "@/systems/settings/components/setting-row";

import { phoneAppLinks, type PhoneAppLink } from "../lib/phone-app-links";

export interface PhoneAppRowProps {
  links?: readonly PhoneAppLink[];
}

/**
 * Store links for the phone app. Show it only while this computer accepts phones. It renders nothing
 * until a store has the app.
 */
export function PhoneAppRow({ links = phoneAppLinks() }: PhoneAppRowProps) {
  const locale = useLocale();

  if (links.length === 0) return null;

  return (
    <SettingRow
      className="pl-8"
      control={
        <div className="flex flex-wrap items-center gap-2">
          {links.map(link => (
            <a
              className={buttonVariants({ size: "xs", variant: "secondary" })}
              href={link.href}
              key={link.store}
              rel="noreferrer"
              target="_blank"
            >
              {link.label}
              <ExternalLink aria-hidden="true" />
            </a>
          ))}
        </div>
      }
      label={m.computers_get_the_compozyos_app({}, { locale })}
    />
  );
}
