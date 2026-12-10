import { useEffect, useState } from "react";

/** Copies text to the clipboard and keeps a short "copied" flag for button feedback. */
export function useCopyFeedback(resetMs = 1600) {
  const [copied, setCopied] = useState<string | null>(null);

  useEffect(() => {
    if (copied === null) return;
    const timer = window.setTimeout(() => setCopied(null), resetMs);
    return () => window.clearTimeout(timer);
  }, [copied, resetMs]);

  const copy = async (key: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(key);
      return true;
    } catch {
      return false;
    }
  };

  return { copied, copy };
}
