/** What a paste brings to a composer. */
export interface ClipboardPaste {
  /** The files to attach; empty when the clipboard has none, or has only a picture of its text. */
  files: File[];
  /** The clipboard has text of its own: the field keeps its default text paste. */
  keepsText: boolean;
}

const LINE_BREAK_RE = /[\r\n]+/u;

/**
 * Tells the files of a clipboard from its text. A clipboard often carries both, and they mean
 * different things:
 *
 * - A copied file adds its name, and "Copy image" adds an `<img>`: only the file is content.
 * - A spreadsheet or a document adds a picture of the selection: only the text is content.
 * - A message with a picture has two contents: the text and the picture both arrive.
 */
export function readClipboardPaste(
  clipboard: Pick<DataTransfer, "files" | "getData" | "types">
): ClipboardPaste {
  const files = Array.from(clipboard.files);
  if (files.length === 0) return { files, keepsText: true };
  const text = clipboard.types.includes("text/plain") ? clipboard.getData("text/plain").trim() : "";
  if (text === "" || namesOnlyFiles(text, files)) return { files, keepsText: false };
  const html = clipboard.types.includes("text/html") ? clipboard.getData("text/html") : "";
  if (html.trim() === "" || !files.every(file => file.type.startsWith("image/"))) {
    return { files, keepsText: true };
  }
  // A parsed document is inert: it runs no script and requests no image.
  const { body } = new DOMParser().parseFromString(html, "text/html");
  if (body.querySelector("img") === null) return { files: [], keepsText: true };
  return { files, keepsText: (body.textContent ?? "").trim() !== "" };
}

function namesOnlyFiles(text: string, files: readonly File[]): boolean {
  // macOS can give a file name and its text in different Unicode forms.
  const names = files.map(file => file.name.normalize("NFC"));
  return text
    .normalize("NFC")
    .split(LINE_BREAK_RE)
    .map(line => line.trim())
    .every(line => line === "" || names.some(name => line === name || line.endsWith(`/${name}`)));
}
