import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_attachments";
import type { Attachment } from "@assistant-ui/react";

import { isImageAttachmentMime } from "@/systems/session/lib/attachment-kinds";
import type { SessionPromptCapability } from "@/systems/session/lib/session-prompt-capability";

import { attachmentFailure, sessionAttachmentTileState } from "../session-attachment-tile-model";

export function sessionComposerSendBlocker({
  attachments,
  locale,
  promptEmbeddedContextCapability,
  promptImageCapability,
}: {
  attachments: readonly Attachment[];
  locale: Locale;
  promptEmbeddedContextCapability: SessionPromptCapability;
  promptImageCapability: SessionPromptCapability;
}): string | null {
  const uploading = attachments.find(
    attachment => sessionAttachmentTileState(attachment) === "uploading"
  );
  if (uploading) return m.web_attachments_saving_file({ name: uploading.name }, { locale });

  const rejected = attachments.some(
    attachment => sessionAttachmentTileState(attachment) === "rejected"
  );
  if (rejected) return m.web_attachments_remove_unsupported_hint({}, { locale });

  const failed = attachments.find(attachment => sessionAttachmentTileState(attachment) === "error");
  if (failed?.status.type === "incomplete") {
    return failed.status.message === undefined
      ? m.web_attachments_save_failed({ name: failed.name }, { locale })
      : attachmentFailure(failed.status.message, locale).label;
  }

  const hasImages = attachments.some(
    attachment => attachment.type === "image" || isImageAttachmentMime(attachment.contentType)
  );
  if (hasImages && promptImageCapability === "unsupported") {
    return m.web_attachments_agent_no_images({}, { locale });
  }

  const hasPDF = attachments.some(attachment => attachment.contentType === "application/pdf");
  if (hasPDF && promptEmbeddedContextCapability === "unsupported") {
    return m.web_attachments_agent_no_pdf({}, { locale });
  }

  const notReady = attachments.find(
    attachment => sessionAttachmentTileState(attachment) !== "ready"
  );
  if (notReady) return m.web_attachments_saving_file({ name: notReady.name }, { locale });

  return null;
}
