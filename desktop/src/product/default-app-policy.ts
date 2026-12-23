import { posix, win32 } from "node:path";

/**
 * Whether the operating system may open a file with its default app. The rule is that opening a
 * file never runs it:
 * - `refuse`: a program, script, installer, shortcut, or a file that says it is one.
 * - `open`: a known document, source, image, or media type.
 * - `ask`: everything else. An unknown type needs the operator's confirmation.
 */
type DefaultAppVerdict = "open" | "ask" | "refuse";

/** Bytes of a file that the verdict needs to recognize a program. */
const FILE_HEAD_BYTES = 16;

export interface DefaultAppHost {
  platform: NodeJS.Platform;
  fs: { stat(path: string): Promise<{ mode: number }> };
  /** The first `length` bytes of a file, fewer when the file is shorter. */
  readHead(path: string, length: number): Promise<Uint8Array>;
}

const words = (value: string): string[] => value.trim().split(/\s+/);

/** Types that some platform runs, installs, or follows when they are opened. */
const RUNNABLE = new Set([
  // macOS
  ...words(`app command tool action workflow terminal term scpt scptd applescript osax pkg mpkg dmg
    xip webloc inetloc fileloc prefpane mobileconfig provisionprofile shortcut kext plugin saver
    bundle framework dylib safariextz`),
  // Linux
  ...words("desktop appimage run bin deb rpm snap flatpak flatpakref flatpakrepo so ko out"),
  // Windows
  ...words(`exe com scr pif cpl bat cmd ps1 psm1 psd1 ps1xml psc1 pssc msi msp mst msix msixbundle
    appx appxbundle appinstaller application appref-ms dll drv sys ocx hta vb vbs vbe jse ws wsf wsh
    wsc sct shb shs scf lnk url website reg inf msc gadget chm hlp library-ms search-ms searchconnector-ms
    settingcontent-ms theme themepack deskthemepack diagcab rdp vhd vhdx iso img xll wll`),
  // Interpreters that some installers register as the default app
  ...words(`sh bash zsh fish ksh csh tcsh nu py pyw pyc pyo pyz pyzw rb rbw pl pm php phar tcl lua
    ahk au3 jar jnlp class ipa apk xpi crx vsix`),
]);

/** `.js` is a document elsewhere, but Windows Script Host runs it. */
const RUNNABLE_ON_WINDOWS = new Set(["js"]);

/** Types whose default app shows or edits them. */
const DOCUMENTS = new Set([
  ...words("txt text md markdown mdx rst adoc org tex bib log diff patch"),
  ...words("pdf epub rtf docx xlsx pptx odt ods odp pages numbers key"),
  ...words("csv tsv json jsonc json5 jsonl ndjson yaml yml toml ini cfg conf properties lock xml"),
  ...words("html htm css scss sass less js mjs cjs jsx ts mts cts tsx vue svelte astro"),
  ...words(`go rs c h cc cpp cxx hpp hh m mm swift kt kts java scala cs fs ex exs erl hs ml clj dart
    zig sql graphql gql proto`),
  ...words("png jpg jpeg gif webp avif bmp ico tif tiff heic heif svg"),
  ...words("mp3 m4a aac wav flac ogg oga opus mp4 m4v mov webm mkv avi"),
  ...words("ttf otf woff woff2"),
]);

/** A script (`#!`), ELF, PE, and the Mach-O and Java class signatures. */
const PROGRAM_SIGNATURES: readonly (readonly number[])[] = [
  [0x23, 0x21],
  [0xef, 0xbb, 0xbf, 0x23, 0x21],
  [0x7f, 0x45, 0x4c, 0x46],
  [0x4d, 0x5a],
  [0xfe, 0xed, 0xfa, 0xce],
  [0xfe, 0xed, 0xfa, 0xcf],
  [0xce, 0xfa, 0xed, 0xfe],
  [0xcf, 0xfa, 0xed, 0xfe],
  [0xca, 0xfe, 0xba, 0xbe],
  [0xbe, 0xba, 0xfe, 0xca],
  [0xca, 0xfe, 0xba, 0xbf],
  [0xbf, 0xba, 0xfe, 0xca],
];

/** The verdict from the name alone; it needs no filesystem access. */
export function defaultAppNameVerdict(platform: NodeJS.Platform, path: string): DefaultAppVerdict {
  const windows = platform === "win32";
  let name = (windows ? win32 : posix).basename(path).toLowerCase();
  if (windows) {
    // `notes.exe:a.txt` names a stream of a program, and Windows drops trailing dots and spaces.
    if (name.includes(":")) return "refuse";
    name = name.replace(/[. ]+$/, "");
  }
  const dot = name.lastIndexOf(".");
  if (dot < 0) return "ask";
  const extension = name.slice(dot + 1);
  if (RUNNABLE.has(extension) || (windows && RUNNABLE_ON_WINDOWS.has(extension))) return "refuse";
  // A dotfile such as `.json` has no extension.
  return dot > 0 && DOCUMENTS.has(extension) ? "open" : "ask";
}

/** The verdict for a real path. A file that cannot be inspected is refused. */
export async function defaultAppVerdict(
  host: DefaultAppHost,
  path: string
): Promise<DefaultAppVerdict> {
  const verdict = defaultAppNameVerdict(host.platform, path);
  if (verdict === "refuse") return "refuse";
  try {
    if (((await host.fs.stat(path)).mode & 0o111) !== 0) return "refuse";
    const head = await host.readHead(path, FILE_HEAD_BYTES);
    const program = PROGRAM_SIGNATURES.some(signature =>
      signature.every((byte, index) => head[index] === byte)
    );
    return program ? "refuse" : verdict;
  } catch {
    return "refuse";
  }
}
