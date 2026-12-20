import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { type QueuedPromptAttachmentSummary } from "../lib/queued-prompt";

function queuedAttachmentSuffix(
  summary: QueuedPromptAttachmentSummary,
  locale: Locale = getLocale()
): string {
  const parts: string[] = [];
  if (summary.imageCount > 0) {
    parts.push(
      `${summary.imageCount} ${summary.imageCount === 1 ? m.composer_image({}, { locale }) : m.composer_images({}, { locale })}`
    );
  }
  if (summary.fileCount > 0) {
    parts.push(
      `${summary.fileCount} ${summary.fileCount === 1 ? m.composer_file_2({}, { locale }) : m.composer_files({}, { locale })}`
    );
  }
  return parts.length > 0 ? `· ${parts.join(" · ")}` : "";
}

export function SessionQueuedAttachmentWell({
  summary,
}: {
  summary: QueuedPromptAttachmentSummary;
}) {
  const locale = useLocale();

  const suffix = queuedAttachmentSuffix(summary, locale);
  return (
    <>
      <span
        data-testid="composer-queued-attachment-well"
        className="grid size-5 shrink-0 place-items-center overflow-hidden rounded-xs border border-line bg-card"
      >
        {summary.preview?.kind === "image" ? (
          <img src={summary.preview.url} alt="" className="size-full object-cover" />
        ) : (
          <span className="font-mono text-micro font-semibold leading-none text-subtle">
            {summary.preview?.kind === "file"
              ? summary.preview.mark
              : m.composer_file({}, { locale })}
          </span>
        )}
      </span>
      {suffix ? <span className="shrink-0 font-mono text-micro text-faint">{suffix}</span> : null}
    </>
  );
}
