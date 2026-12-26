export interface BrowserDownloadRow {
  id: string;
  name: string;
  /** Bytes of the complete file. */
  size?: number;
  /** A file without a status waits for the operator to save it. */
  status?: "progress" | "done" | "failed" | "kept";
  /** Bytes that arrived, while the desktop app downloads the file. No other client reports them. */
  received?: number;
  /** The page sends this file to the daemon. Only the page can start it again. */
  transfer?: true;
  /** The agent that downloaded the file. */
  agent?: string;
  /** Localize desktop failure codes when the list renders. */
  reason?: "expired";
  /** Why the download failed. */
  error?: string;
}

export function saveBrowserFile(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  try {
    const link = document.createElement("a");
    link.download = name.replace(/[/\\]/g, "_");
    link.href = url;
    link.click();
  } finally {
    // Let the browser start the download before releasing the URL.
    setTimeout(() => URL.revokeObjectURL(url), 0);
  }
}
