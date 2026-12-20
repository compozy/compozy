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
