import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_attachments";
import * as files from "@compozy/i18n/messages/composer_files";
import * as actions from "@compozy/i18n/messages/session_actions";
import type { Attachment } from "@assistant-ui/react";

import {
  ATTACHMENT_ALLOWED_REASON,
  attachmentsFromPromptMessageParts,
  formatAttachmentSize,
} from "@/systems/session/lib/attachment-kinds";

export type SessionAttachmentTileState = "ready" | "uploading" | "error" | "rejected";

export interface SessionAttachmentTileModel {
  id: string;
  name: string;
  mimeType?: string;
  bytes?: number;
  file?: File;
  height?: number;
  width?: number;
  state: SessionAttachmentTileState;
  sizeLabel: string;
  retryable: boolean;
}

export function sessionAttachmentTileState(attachment: Attachment): SessionAttachmentTileState {
  if (attachment.status.type === "running") return "uploading";
  if (attachment.status.type === "complete") return "ready";
  if (attachment.status.type === "requires-action") return "ready";
  if (attachment.status.type === "incomplete") {
    if (attachment.status.message === ATTACHMENT_ALLOWED_REASON) return "rejected";
    return "error";
  }
  return "ready";
}

export function attachmentFailure(message: string | undefined, locale = getLocale()) {
  if (
    message === undefined ||
    message === actions.session_actions_couldnt_save({}, { locale: "en" })
  ) {
    return { label: actions.session_actions_couldnt_save({}, { locale }), retryable: true };
  }
  const limit = actions.session_actions_file_exceeds_the_server_upload_limit;
  return {
    label: message === limit({}, { locale: "en" }) ? limit({}, { locale }) : message,
    retryable: false,
  };
}

export function sessionAttachmentTileModel(
  attachment: Attachment,
  locale = getLocale()
): SessionAttachmentTileModel {
  const state = sessionAttachmentTileState(attachment);
  const [uploaded] = attachmentsFromPromptMessageParts(attachment.content);
  const bytes = attachment.file?.size;
  let sizeLabel = bytes === undefined ? "" : formatAttachmentSize(bytes, locale);
  let retryable = false;
  if (state === "uploading") sizeLabel = m.web_attachments_saving({}, { locale });
  if (state === "rejected") sizeLabel = files.composer_files_allowed_types({}, { locale });
  if (state === "error" && attachment.status.type === "incomplete") {
    const failure = attachmentFailure(attachment.status.message, locale);
    sizeLabel = failure.label;
    retryable = failure.retryable;
  }
  return {
    id: attachment.id,
    name: attachment.name,
    mimeType: attachment.contentType,
    bytes,
    file: attachment.file,
    ...(uploaded?.width && uploaded?.height
      ? { height: uploaded.height, width: uploaded.width }
      : {}),
    state,
    sizeLabel,
    retryable,
  };
}
