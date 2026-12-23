import type { AppLocation, LocatableApp } from "./open-target-locator";

/** How an editor's CLI takes a position; `none` opens the path without one. */
type LineStyle = "vscode" | "jetbrains" | "xed" | "mate" | "colon" | "none";

interface OpenTargetEntry extends LocatableApp {
  label: string;
  /** CLI looked up on the login-shell PATH (`.exe` on Windows); absent for a bundle-only app. */
  binary?: string;
  /** macOS bundle identifier, used when the CLI is not on PATH. */
  bundle: string;
  /** Windows GUI executable one directory above the CLI shim, when the shim is a batch file. */
  windowsExe?: string;
  /** The app exists on macOS only, so its CLI name means something else elsewhere. */
  darwinOnly?: boolean;
  line: LineStyle;
}

/**
 * The built-in Open in catalog (file-explorer spec §3a). Argv is fixed per entry. The first
 * detected entry leads the file menu, so a new editor goes at the end.
 */
export const OPEN_TARGETS: readonly OpenTargetEntry[] = [
  {
    id: "cursor",
    label: "Cursor",
    binary: "cursor",
    bundle: "com.todesktop.230313mzl4w4u92",
    windowsExe: "Cursor.exe",
    line: "vscode",
  },
  {
    id: "vscode",
    label: "VS Code",
    binary: "code",
    bundle: "com.microsoft.VSCode",
    windowsExe: "Code.exe",
    line: "vscode",
  },
  {
    id: "vscode-insiders",
    label: "VS Code Insiders",
    binary: "code-insiders",
    bundle: "com.microsoft.VSCodeInsiders",
    windowsExe: "Code - Insiders.exe",
    line: "vscode",
  },
  {
    id: "windsurf",
    label: "Windsurf",
    binary: "windsurf",
    bundle: "com.exafunction.windsurf",
    windowsExe: "Windsurf.exe",
    line: "vscode",
  },
  { id: "zed", label: "Zed", binary: "zed", bundle: "dev.zed.Zed", line: "colon" },
  {
    id: "sublime",
    label: "Sublime Text",
    binary: "subl",
    bundle: "com.sublimetext.4",
    line: "colon",
  },
  {
    id: "idea",
    label: "IntelliJ IDEA",
    binary: "idea",
    bundle: "com.jetbrains.intellij",
    line: "jetbrains",
  },
  {
    id: "webstorm",
    label: "WebStorm",
    binary: "webstorm",
    bundle: "com.jetbrains.WebStorm",
    line: "jetbrains",
  },
  {
    id: "goland",
    label: "GoLand",
    binary: "goland",
    bundle: "com.jetbrains.goland",
    line: "jetbrains",
  },
  {
    id: "pycharm",
    label: "PyCharm",
    binary: "pycharm",
    bundle: "com.jetbrains.pycharm",
    line: "jetbrains",
  },
  { id: "xcode", label: "Xcode", binary: "xed", bundle: "com.apple.dt.Xcode", line: "xed" },
  {
    id: "android-studio",
    label: "Android Studio",
    binary: "studio",
    bundle: "com.google.android.studio",
    line: "jetbrains",
  },
  { id: "fleet", label: "Fleet", binary: "fleet", bundle: "com.jetbrains.fleet", line: "none" },
  {
    id: "vscodium",
    label: /* i18n-keep: product name */ "VSCodium",
    binary: "codium",
    bundle: "com.vscodium",
    windowsExe: "VSCodium.exe",
    line: "vscode",
  },
  {
    // The IDE. `com.google.antigravity` is the agent app, which does not edit files.
    id: "antigravity",
    label: /* i18n-keep: product name */ "Antigravity IDE",
    binary: "antigravity-ide",
    bundle: "com.google.antigravity-ide",
    line: "vscode",
  },
  // No CLI: `kiro` on PATH can be the terminal agent, which takes other arguments.
  {
    id: "kiro",
    label: /* i18n-keep: product name */ "Kiro",
    bundle: "dev.kiro.desktop",
    line: "vscode",
  },
  {
    id: "trae",
    label: /* i18n-keep: product name */ "Trae",
    binary: "trae",
    bundle: "com.trae.app",
    line: "vscode",
  },
  {
    id: "clion",
    label: /* i18n-keep: product name */ "CLion",
    binary: "clion",
    bundle: "com.jetbrains.CLion",
    line: "jetbrains",
  },
  {
    id: "rider",
    label: /* i18n-keep: product name */ "Rider",
    binary: "rider",
    bundle: "com.jetbrains.rider",
    line: "jetbrains",
  },
  {
    id: "phpstorm",
    label: /* i18n-keep: product name */ "PhpStorm",
    binary: "phpstorm",
    bundle: "com.jetbrains.PhpStorm",
    line: "jetbrains",
  },
  {
    id: "rubymine",
    label: /* i18n-keep: product name */ "RubyMine",
    binary: "rubymine",
    bundle: "com.jetbrains.rubymine",
    line: "jetbrains",
  },
  {
    id: "rustrover",
    label: /* i18n-keep: product name */ "RustRover",
    binary: "rustrover",
    bundle: "com.jetbrains.rustrover",
    line: "jetbrains",
  },
  {
    id: "nova",
    label: /* i18n-keep: product name */ "Nova",
    bundle: "com.panic.Nova",
    line: "none",
  },
  {
    id: "textmate",
    label: /* i18n-keep: product name */ "TextMate",
    binary: "mate",
    bundle: "com.macromates.TextMate",
    darwinOnly: true,
    line: "mate",
  },
  // No CLI: `emacs` on PATH can be a terminal build, which shows no window here.
  {
    id: "emacs",
    label: /* i18n-keep: product name */ "Emacs",
    bundle: "org.gnu.Emacs",
    line: "none",
  },
];

export function openTargetEntry(id: string): OpenTargetEntry | undefined {
  return OPEN_TARGETS.find(target => target.id === id);
}

function targetTemplate(id: string, withLine: boolean): string[] {
  const style = openTargetEntry(id)?.line ?? "none";
  if (!withLine || style === "none") return ["{path}"];
  if (style === "jetbrains" || style === "xed") return ["--line", "{line}", "{path}"];
  if (style === "mate") return ["-l", "{line}:{col}", "{path}"];
  if (style === "vscode") return ["-g", "{path}:{line}:{col}"];
  return ["{path}:{line}:{col}"];
}

/** Editors whose second instance hands its arguments to the running one and exits. */
const HANDOFF_STYLES: ReadonlySet<LineStyle> = new Set(["vscode", "jetbrains"]);

/**
 * The whole argv template for an editor found at `location`. `open --args` reaches only a new
 * instance, so a running editor needs `-n`. An editor without that handoff gets the path as a
 * document, which carries no line.
 */
export function editorTemplate(id: string, location: AppLocation, withLine: boolean): string[] {
  if (location.kind === "binary") return [location.path, ...targetTemplate(id, withLine)];
  const style = openTargetEntry(id)?.line ?? "none";
  return HANDOFF_STYLES.has(style)
    ? ["/usr/bin/open", "-n", "-a", location.path, "--args", ...targetTemplate(id, withLine)]
    : ["/usr/bin/open", "-a", location.path, "{path}"];
}

/** Whether a launch of the editor found at `location` passes the line. */
export function targetSupportsLine(id: string, location: AppLocation): boolean {
  return editorTemplate(id, location, true).some(arg => arg.includes("{line}"));
}
