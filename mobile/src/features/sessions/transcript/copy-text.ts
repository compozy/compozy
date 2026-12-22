import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import * as Clipboard from "expo-clipboard";
import { useEffect, useState } from "react";
import { AccessibilityInfo } from "react-native";

import type { Message } from "./messages";

/** How long a check mark stays after a copy. */
const COPIED_MS = 1_600;

/** What a copy control takes. */
export type CopySubject = "message" | "path" | "output" | "errors";

const WORDS: Record<CopySubject, { action: Message; done: Message; failed: Message }> = {
  message: {
    action: m.mobile_transcript_copy_message,
    done: m.mobile_transcript_message_copied,
    failed: m.mobile_transcript_couldnt_copy_message,
  },
  path: {
    action: m.mobile_transcript_copy_path,
    done: m.mobile_transcript_path_copied,
    failed: m.mobile_transcript_couldnt_copy_path,
  },
  output: {
    action: m.mobile_transcript_copy_output,
    done: m.mobile_transcript_output_copied,
    failed: m.mobile_transcript_couldnt_copy_output,
  },
  errors: {
    action: m.mobile_transcript_copy_errors,
    done: m.mobile_transcript_errors_copied,
    failed: m.mobile_transcript_couldnt_copy_errors,
  },
};

/** Copies a text and says the result to a screen reader. */
async function copyText(text: string, subject: CopySubject, locale: Locale): Promise<boolean> {
  // The clipboard answers false when the system refused the text.
  const done = await Clipboard.setStringAsync(text).catch(() => false);
  const { done: copied, failed } = WORDS[subject];
  AccessibilityInfo.announceForAccessibility((done ? copied : failed)({}, { locale }));
  return done;
}

export interface CopyControl {
  /** True for a short time after the text went out. */
  copied: boolean;
  /** The name of the control in its state: "Copy path", "Copied". */
  label: string;
  copy(): void;
}

export function useCopy(text: string, subject: CopySubject): CopyControl {
  const locale = useLocale();
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), COPIED_MS);
    return () => clearTimeout(timer);
  }, [copied]);

  return {
    copied,
    label: (copied ? m.mobile_transcript_copied : WORDS[subject].action)({}, { locale }),
    copy: () => void copyText(text, subject, locale).then(setCopied),
  };
}
