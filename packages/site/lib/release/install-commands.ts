export const VERIFIED_INSTALLER_COMMAND = "curl -fsSL https://compozy.com/install.sh | sh";
export const HOMEBREW_INSTALL_COMMAND = "brew install compozy/compozy/compozy";
export const NPM_INSTALL_COMMAND = "npm install -g @compozy/cli";

/** Three commands that work on a new install, in any folder. */
export const FIRST_RUN_COMMANDS = [
  "compozy daemon start",
  "compozy account login",
  "compozy session new --agent general --name first-run",
] as const;

export function curlPinnedInstallCommand(tag: string): string {
  return `curl -fsSL https://compozy.com/install.sh | sh -s -- --version ${tag} --dir "$HOME/.local/bin"`;
}

export function curlEnvInstallCommand(tag: string): string {
  return [
    "curl -fsSL https://compozy.com/install.sh |",
    `  COMPOZY_VERSION=${tag} COMPOZY_INSTALL_DIR="$HOME/.local/bin" COMPOZY_SKIP_BOOTSTRAP=1 sh`,
  ].join("\n");
}
