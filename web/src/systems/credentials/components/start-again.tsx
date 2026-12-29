import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { useState } from "react";

import type { SourceChange } from "../lib/source-change";

import { SourceTokenDialog } from "./source-token-dialog";

/** The only way back when no device can approve: the 1Password token, and new devices. */
export function StartAgain({
  startAgain,
}: {
  startAgain: (token: string) => Promise<SourceChange>;
}) {
  const locale = useLocale();
  const [open, setOpen] = useState(false);
  return (
    <>
      <p className="text-form-input leading-normal text-pretty text-fg-2">
        {m.credentials_start_again_here({}, { locale })}
      </p>
      <Button
        className="self-start"
        onClick={() => setOpen(true)}
        size="sm"
        type="button"
        variant="secondary"
      >
        {m.credentials_start_again_action({}, { locale })}
      </Button>
      <SourceTokenDialog
        confirmLabel={m.credentials_start_again_action({}, { locale })}
        description={m.credentials_start_again_description({}, { locale })}
        onOpenChange={setOpen}
        open={open}
        send={startAgain}
        title={m.credentials_start_again_title({}, { locale })}
        warning={m.credentials_start_again_effects({}, { locale })}
      />
    </>
  );
}
