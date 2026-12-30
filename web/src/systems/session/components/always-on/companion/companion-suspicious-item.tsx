import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@compozy/ui";
import { useState } from "react";
import type { SuspiciousItem } from "../../../adapters/companion-needs-api";
import type { CompanionNeeds } from "../../../hooks/use-companion-needs";

function explainRule(rule: string, locale: Locale) {
  switch (rule) {
    case "credential-request":
      return m.session_background_needs_credentials({}, { locale });
    case "role-change":
      return m.session_background_needs_role({}, { locale });
    case "instruction-override":
      return m.session_background_needs_override({}, { locale });
    case "hidden-html":
    case "split-instruction":
    case "bidi-control":
    case "unicode-tag":
      return m.session_background_needs_hidden({}, { locale });
    default:
      return m.session_background_needs_suspicious({}, { locale });
  }
}

export function CompanionSuspiciousItem({
  item,
  needs,
  readOnly,
}: {
  item: SuspiciousItem;
  needs: CompanionNeeds;
  readOnly: boolean;
}) {
  const locale = useLocale();
  const [review, setReview] = useState(false);
  const decide = readOnly ? undefined : needs.onDecideSuspicious;
  const give = m.session_background_needs_give({}, { locale });
  return (
    <div className="flex min-w-0 flex-col gap-2 rounded-md bg-card p-3 text-small-body shadow-card">
      <h4 className="break-words font-medium text-fg-strong">
        {[item.source, item.source_ref].filter(Boolean).join(" · ")}
      </h4>
      <p className="text-muted-foreground">{explainRule(item.rule, locale)}</p>
      {decide ? (
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="xs"
            variant="secondary"
            disabled={needs.busy || !item.content_redacted}
            onClick={() => setReview(true)}
          >
            {give}
          </Button>
          <Button
            type="button"
            size="xs"
            variant="ghost"
            disabled={needs.busy}
            onClick={() => decide(item.id, "dismiss")}
          >
            {m.session_background_needs_discard({}, { locale })}
          </Button>
          <Dialog open={review} onOpenChange={setReview}>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>{give}</DialogTitle>
                <DialogDescription>
                  {m.session_background_needs_review({}, { locale })}
                </DialogDescription>
              </DialogHeader>
              <pre
                className="max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-md bg-sunken p-3 text-small-body"
                dir="auto"
              >
                {item.content_redacted}
              </pre>
              <DialogFooter>
                <Button type="button" variant="secondary" onClick={() => setReview(false)}>
                  {m.session_background_needs_cancel({}, { locale })}
                </Button>
                <Button
                  type="button"
                  disabled={needs.busy}
                  onClick={() => {
                    setReview(false);
                    decide(item.id, "release");
                  }}
                >
                  {give}
                </Button>
              </DialogFooter>
            </DialogContent>
          </Dialog>
        </div>
      ) : null}
    </div>
  );
}
