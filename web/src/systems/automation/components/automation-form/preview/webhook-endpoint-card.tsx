import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { cn, CopyIconButton } from "@compozy/ui";

import type { CurlLine } from "../../../lib/trigger-preview";
import { PreviewCard } from "./preview-card";

interface WebhookEndpointCardProps {
  url: string;
  curl: CurlLine[];
}

/** Real webhook endpoint URL + signed curl example, with copy-to-clipboard. */
export function WebhookEndpointCard({ url, curl }: WebhookEndpointCardProps) {
  const locale = useLocale();

  return (
    <PreviewCard label={m.automation_webhook_endpoint({}, { locale })}>
      <div className="mb-2.5 flex items-center gap-2 rounded-md border border-line-soft bg-rail px-2.5 py-2">
        <span className="rounded-xs bg-success-tint px-1.5 py-0.5 font-mono text-badge font-semibold text-success">
          POST
        </span>
        <span className="min-w-0 flex-1 wrap-anywhere select-text font-mono text-form-hint text-fg">
          {url}
        </span>
        <CopyIconButton
          copyLabel={m.automation_copy_webhook_url({}, { locale })}
          copiedLabel={m.automation_webhook_url_copied({}, { locale })}
          value={url}
        />
      </div>
      <pre className="overflow-x-auto rounded-md border border-line-soft bg-rail p-3 font-mono text-form-hint leading-relaxed whitespace-pre text-fg">
        {curl.map(line => (
          <div key={line.map(segment => segment.text).join("")}>
            {line.map(segment => (
              <span
                key={segment.text}
                className={cn(
                  segment.tone === "keyword" && "text-info",
                  segment.tone === "string" && "text-success"
                )}
              >
                {segment.text}
              </span>
            ))}
          </div>
        ))}
      </pre>
    </PreviewCard>
  );
}
