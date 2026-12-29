import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { SecretField } from "@compozy/ui";

import type { TokenForm } from "../hooks/use-token-form";
import { sourceProblemText } from "../lib/source-text";

/** Where a person pastes the token. Nothing reads it back. */
export function SourceTokenField({ form, id }: { form: TokenForm; id: string }) {
  const locale = useLocale();
  return (
    <div className="flex flex-col gap-2">
      <SecretField
        error={form.problem ? sourceProblemText(form.problem, locale) : undefined}
        id={id}
        label={m.credentials_token({}, { locale })}
        onValueChange={form.setToken}
        required
        saving={form.sending}
        value={form.token}
      />
      {form.sending ? (
        <p className="text-form-hint text-subtle" role="status">
          {m.credentials_checking_token({}, { locale })}
        </p>
      ) : null}
    </div>
  );
}
