import { posix, win32 } from "node:path";

/**
 * Credential locations relative to home. A target under any of them always confirms, even
 * inside a root: `user_scope.work_dir` is agent-mutable, so a root alone must never make
 * credentials one click away.
 */
const SENSITIVE_HOME_ENTRIES = [
  ".ssh",
  ".gnupg",
  ".aws",
  ".kube",
  ".docker",
  ".config/gh",
  ".netrc",
] as const;

/**
 * Credential files by name, or by folder and name, in lowercase. Keep both lists equal to
 * `sensitivePatterns` in internal/fileutil/sensitive.go, which the viewer and ACP use.
 */
const SENSITIVE_FILES: ReadonlySet<string> = new Set([
  ".envrc",
  ".dev.vars",
  ".npmrc",
  ".pypirc",
  ".netrc",
  ".git-credentials",
  ".pgpass",
  ".my.cnf",
  ".htpasswd",
  ".vault-token",
  ".terraformrc",
  "credentials.json",
  "application_default_credentials.json",
  "serviceaccountkey.json",
  "kubeconfig",
  ".kube/config",
  ".aws/credentials",
  ".docker/config.json",
  ".cargo/credentials",
  ".cargo/credentials.toml",
  ".gem/credentials",
]);

const SENSITIVE_FILE_PATTERNS: readonly RegExp[] = [
  /^\.env\./,
  /\.(env|pem|key|p12|pfx|ppk|jks|keystore|kdbx|tfvars|tfstate)$/,
  /\.tfvars\.json$/,
  /\.tfstate\..*backup$/,
  /^id_(rsa|dsa|ecdsa|ed25519)/,
  /^(service-account.*|client_secret_.*|.*firebase-adminsdk.*)\.json$/,
];

/** Lexical, filesystem-free path rules for one platform. */
export class FileOpenPolicy {
  readonly #path: typeof posix;
  readonly #foldCase: boolean;
  readonly #foldSensitiveCase: boolean;

  constructor(platform: NodeJS.Platform) {
    this.#path = platform === "win32" ? win32 : posix;
    // Only win32 folds case. macOS volumes may be case-sensitive, so a lexical case mismatch
    // stays outside (and confirms); on a case-insensitive volume `realpath` returns the
    // on-disk case for both the target and the roots, so the real-path check still matches.
    this.#foldCase = platform === "win32";
    // The credential set is never resolved, so `~/.AWS` on a case-insensitive macOS volume
    // must still match `.aws`; folding here only ever adds a confirmation.
    this.#foldSensitiveCase = platform === "win32" || platform === "darwin";
  }

  /** Expands a leading `~/` with `home` and normalizes `.`/`..` segments lexically. */
  expand(path: string, home: string): string {
    const expanded = /^~[\\/]/.test(path) ? this.#path.join(home, path.slice(2)) : path;
    return this.#path.resolve(expanded);
  }

  normalize(path: string): string {
    return this.#path.resolve(path);
  }

  /** True when `target` equals `root` or is a separator-aware descendant of it. */
  contains(root: string, target: string): boolean {
    return this.#containsKeys(this.#key(root), this.#key(target));
  }

  same(left: string, right: string): boolean {
    return this.#key(left) === this.#key(right);
  }

  /** A root that is the filesystem root, a home directory, or an ancestor of one never counts. */
  discardsRoot(root: string, homes: readonly string[]): boolean {
    if (this.same(root, this.#path.parse(root).root)) return true;
    return homes.some(home => this.contains(root, home));
  }

  /** Recognizes credential file names and fixed credential locations under any home. */
  isSensitive(target: string, homes: readonly string[]): boolean {
    const basename = this.#path.basename(target).toLowerCase();
    const folder = this.#path.basename(this.#path.dirname(target)).toLowerCase();
    const sample = [".env.example", ".env.sample", ".env.template"].includes(basename);
    if (
      !sample &&
      (SENSITIVE_FILES.has(basename) ||
        SENSITIVE_FILES.has(`${folder}/${basename}`) ||
        SENSITIVE_FILE_PATTERNS.some(pattern => pattern.test(basename)))
    )
      return true;
    return homes.some(home =>
      SENSITIVE_HOME_ENTRIES.some(entry =>
        this.#containsKeys(
          this.#key(this.#path.join(home, entry), this.#foldSensitiveCase),
          this.#key(target, this.#foldSensitiveCase)
        )
      )
    );
  }

  #containsKeys(root: string, target: string): boolean {
    const relative = this.#path.relative(root, target);
    if (relative === "") return true;
    // win32 returns an absolute path when the drives differ.
    if (this.#path.isAbsolute(relative)) return false;
    return relative !== ".." && !relative.startsWith(`..${this.#path.sep}`);
  }

  #key(path: string, foldCase = this.#foldCase): string {
    const normalized = this.#path.resolve(path);
    return foldCase ? normalized.toLowerCase() : normalized;
  }
}
