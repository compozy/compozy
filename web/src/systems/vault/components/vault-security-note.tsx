import { Link } from "@tanstack/react-router";
import { Button } from "@compozy/ui";
import { Lock, ShieldCheck } from "@compozy/ui/icons";

/** The line above the secrets: what the vault keeps and what it never shows again. */
export function VaultSecurityNote({ browser = false }: { browser?: boolean }) {
  return (
    <div className="mb-3 flex min-w-0 flex-wrap items-baseline justify-between gap-x-4">
      <p
        className="flex items-center gap-2 text-eyebrow text-subtle"
        data-testid="vault-page-sec-note"
      >
        <Lock aria-hidden="true" className="size-3 shrink-0 text-faint" />
        Values are encrypted. You can't view a secret after you save it.
      </p>
      {browser && <BrowserPolicyNote />}
    </div>
  );
}

export function BrowserPolicyNote() {
  return (
    <div className="flex flex-wrap items-center gap-x-2 text-form-hint text-subtle">
      Approve each origin before the browser can use this secret.
      <Button
        nativeButton={false}
        render={<Link to="/settings/browser" />}
        size="sm"
        variant="ghost"
      >
        <ShieldCheck aria-hidden /> Configure origin policy
      </Button>
    </div>
  );
}
