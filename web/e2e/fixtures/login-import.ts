import { execFile } from "node:child_process";
import { mkdir, symlink, writeFile } from "node:fs/promises";
import path from "node:path";
import process from "node:process";
import { promisify } from "node:util";

const execFileAsync = promisify(execFile);
const dayMs = 24 * 60 * 60 * 1000;

/** One cookie in the synthetic Chrome of a test. No test reads the Chrome of this computer. */
export interface ChromeLogin {
  host: string;
  name: string;
  value: string;
}

/** The daemon with a synthetic Keychain. The production daemon refuses an import without a signature. */
export function loginImportDaemonBinary(): string {
  const binary = process.env.COMPOZY_E2E_LOGIN_IMPORT_DAEMON_BIN?.trim();
  if (!binary) throw new Error("Run the login import scenarios through make test-e2e-web.");
  return binary;
}

/** Writes the synthetic Chrome in the test home. Returns the settings that the daemon needs. */
export async function seedChromeLogins(
  binary: string,
  homeDir: string,
  logins: readonly ChromeLogin[]
): Promise<NodeJS.ProcessEnv> {
  const folder = path.join(homeDir, "synthetic-chrome");
  const expires = new Date(Date.now() + dayMs).toISOString();
  // Chrome stores 1 for SameSite=Lax. A cookie with SameSite=None needs HTTPS.
  const cookies = logins.map(login => ({ ...login, expires, sameSite: 1 }));
  await execFileAsync(binary, ["seed-chrome", folder, JSON.stringify(cookies)]);
  return { COMPOZY_BROWSER_CHROME_USER_DATA_DIR: folder };
}

/** The next macOS prompt of this daemon answers Deny. The prompt after it gives access. */
export async function denyNextKeychainPrompt(homeDir: string): Promise<void> {
  await writeFile(path.join(homeDir, "deny-next-keychain-prompt"), "");
}

/**
 * An import works only with the Chromium that CompozyOS manages, so a custom path cannot be in the
 * configuration. This link puts the Chromium of the runner in the cache of the isolated daemon.
 */
export async function linkManagedChromium(
  executable: string,
  operatorHomeDir: string
): Promise<void> {
  const cache = process.platform === "darwin" ? path.join("Library", "Caches") : ".cache";
  const link = path.join(operatorHomeDir, cache, "compozy", "chrome-headless-shell");
  await mkdir(path.dirname(link), { recursive: true });
  // The executable is in <cache>/<platform>/<version>.
  await symlink(path.resolve(path.dirname(executable), "..", ".."), link, "dir");
}
