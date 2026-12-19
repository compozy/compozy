import * as m from "@compozy/i18n/messages/vault";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { buttonVariants } from "@compozy/ui";
import { Lock, ShieldCheck } from "@compozy/ui/icons";

/** The line above the secrets: what the vault keeps and what it never shows again. */
export function VaultSecurityNote({ browser = false }: { browser?: boolean }) {
  const locale = useLocale();

  return (
    <div className="mb-3 flex min-w-0 flex-wrap items-baseline justify-between gap-x-4">
      <p
        className="flex items-center gap-2 text-eyebrow text-subtle"
        data-testid="vault-page-sec-note"
      >
        <Lock aria-hidden="true" className="size-3 shrink-0 text-faint" />
        {m.vault_values_are_encrypted_you_cant_view_a_secret({}, { locale })}
      </p>
      {browser && <BrowserPolicyNote />}
    </div>
  );
}

export function BrowserPolicyNote() {
  const locale = useLocale();

  return (
    <div className="flex flex-wrap items-center gap-x-2 text-form-hint text-subtle">
      {m.vault_approve_each_origin_before_the_browser_can_use({}, { locale })}
      <Link to="/settings/browser" className={buttonVariants({ size: "sm", variant: "ghost" })}>
        <ShieldCheck aria-hidden />
        {m.vault_configure_origin_policy({}, { locale })}
      </Link>
    </div>
  );
}
