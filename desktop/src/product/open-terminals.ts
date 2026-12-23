import type { AppLocation, LocatableApp } from "./open-target-locator";

/** How one platform starts a terminal in a folder. */
interface TerminalLauncher {
  /** CLI looked up on the login-shell PATH (`.exe` on Windows). */
  binary?: string;
  /** macOS bundle identifier. */
  bundle?: string;
  /** Arguments after the executable; `app` is the located bundle or executable. */
  args(folder: string, app: string): string[];
}

interface TerminalEntry {
  id: string;
  label: string;
  darwin?: TerminalLauncher;
  linux?: TerminalLauncher;
  win32?: TerminalLauncher;
}

/** A terminal ready to spawn. `cwd` is the folder too, for one that reads its own directory. */
interface TerminalLaunch {
  executable: string;
  args: string[];
  cwd: string;
}

/** These bundles open a folder that LaunchServices hands them. */
const openFolder = (folder: string, app: string): string[] => ["-a", app, folder];

/** These bundles read the folder from their arguments, which `open` gives only to a new instance. */
const openWithArgs =
  (args: (folder: string) => string[]) =>
  (folder: string, app: string): string[] => ["-n", "-a", app, "--args", ...args(folder)];

const wezterm = (folder: string): string[] => ["start", "--cwd", folder];
const kitty = (folder: string): string[] => ["--directory", folder];
const alacritty = (folder: string): string[] => ["--working-directory", folder];
const workingDirectory = (folder: string): string[] => [`--working-directory=${folder}`];

/**
 * The built-in terminals. A terminal always receives a folder, never a file: the macOS
 * terminals run an executable file that they are asked to open.
 */
export const OPEN_TERMINALS: readonly TerminalEntry[] = [
  {
    id: "terminal",
    label: /* i18n-keep: product name */ "Terminal",
    darwin: { bundle: "com.apple.Terminal", args: openFolder },
  },
  {
    id: "iterm",
    label: /* i18n-keep: product name */ "iTerm",
    darwin: { bundle: "com.googlecode.iterm2", args: openFolder },
  },
  {
    id: "ghostty",
    label: /* i18n-keep: product name */ "Ghostty",
    // The macOS CLI cannot start the terminal, so only the bundle counts there.
    darwin: { bundle: "com.mitchellh.ghostty", args: openFolder },
    linux: { binary: "ghostty", args: workingDirectory },
  },
  {
    id: "warp",
    label: /* i18n-keep: product name */ "Warp",
    darwin: {
      bundle: "dev.warp.Warp-Stable",
      args: (folder, app) => [
        "-a",
        app,
        `warp://action/new_window?path=${encodeURIComponent(folder)}`,
      ],
    },
  },
  {
    id: "wezterm",
    label: /* i18n-keep: product name */ "WezTerm",
    darwin: { bundle: "com.github.wez.wezterm", args: openWithArgs(wezterm) },
    linux: { binary: "wezterm", args: wezterm },
  },
  {
    id: "kitty",
    label: /* i18n-keep: product name */ "kitty",
    darwin: { bundle: "net.kovidgoyal.kitty", args: openWithArgs(kitty) },
    linux: { binary: "kitty", args: kitty },
  },
  {
    id: "alacritty",
    label: /* i18n-keep: product name */ "Alacritty",
    darwin: { bundle: "org.alacritty", args: openWithArgs(alacritty) },
    linux: { binary: "alacritty", args: alacritty },
  },
  {
    id: "windows-terminal",
    label: /* i18n-keep: product name */ "Windows Terminal",
    // `wt` splits its arguments at `;`, which a folder name may contain. The folder goes only
    // through the working directory.
    win32: { binary: "wt", args: () => ["-d", "."] },
  },
  {
    id: "gnome-terminal",
    label: /* i18n-keep: product name */ "GNOME Terminal",
    linux: { binary: "gnome-terminal", args: workingDirectory },
  },
  {
    id: "ptyxis",
    label: /* i18n-keep: product name */ "Ptyxis",
    linux: { binary: "ptyxis", args: folder => ["--new-window", ...workingDirectory(folder)] },
  },
  {
    id: "konsole",
    label: /* i18n-keep: product name */ "Konsole",
    linux: { binary: "konsole", args: folder => ["--workdir", folder] },
  },
  {
    id: "xfce4-terminal",
    label: /* i18n-keep: product name */ "Xfce Terminal",
    linux: { binary: "xfce4-terminal", args: workingDirectory },
  },
  {
    id: "foot",
    label: /* i18n-keep: product name */ "foot",
    linux: { binary: "foot", args: workingDirectory },
  },
];

export function openTerminalEntry(id: string): TerminalEntry | undefined {
  return OPEN_TERMINALS.find(terminal => terminal.id === id);
}

function terminalLauncher(
  terminal: TerminalEntry,
  platform: NodeJS.Platform
): TerminalLauncher | undefined {
  return platform === "darwin" || platform === "linux" || platform === "win32"
    ? terminal[platform]
    : undefined;
}

/** What detection looks for on `platform`, or `null` when the terminal does not exist there. */
export function locatableTerminal(
  terminal: TerminalEntry,
  platform: NodeJS.Platform
): LocatableApp | null {
  const launcher = terminalLauncher(terminal, platform);
  if (!launcher) return null;
  const { binary, bundle } = launcher;
  return { id: terminal.id, ...(binary ? { binary } : {}), ...(bundle ? { bundle } : {}) };
}

export function terminalLaunch(
  terminal: TerminalEntry,
  platform: NodeJS.Platform,
  location: AppLocation,
  folder: string
): TerminalLaunch | null {
  const launcher = terminalLauncher(terminal, platform);
  if (!launcher) return null;
  return {
    executable: location.kind === "bundle" ? "/usr/bin/open" : location.path,
    args: launcher.args(folder, location.path),
    cwd: folder,
  };
}
