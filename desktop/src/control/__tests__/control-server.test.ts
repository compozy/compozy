import { execFile } from "node:child_process";
import {
  chmod,
  mkdir,
  mkdtemp,
  readFile,
  readdir,
  rm,
  stat,
  symlink,
  writeFile,
} from "node:fs/promises";
import { createConnection } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { promisify } from "node:util";
import { beforeAll, describe, expect, it } from "vitest";

import { writeFileAtomic } from "../../files/atomic-write";
import { ensurePrivateDirectory } from "../../files/private-directory";
import { resolveDesktopPaths } from "../../home";
import { ControlServer } from "../control-server";
import { controlEndpoint } from "../control-endpoint";
import { deleteControlToken, rotateControlToken, tokenMatches } from "../control-token";
import { publishLegacyControl, removeLegacyControl } from "../legacy-control";

interface WireResponse {
  readonly schema_version: number;
  readonly id: number;
  readonly result?: unknown;
  readonly error?: { readonly code: string; readonly message: string };
}

async function sendRawRequest(path: string, payload: string): Promise<string> {
  const endpoint = await controlEndpoint(path);
  return await new Promise((resolve, reject) => {
    const socket = createConnection(endpoint);
    let response = "";
    socket.setEncoding("utf8");
    socket.once("error", reject);
    socket.on("data", chunk => (response += chunk));
    socket.once("end", () => {
      resolve(response);
    });
    // Windows named pipes do not support TCP-style half-close; keep the pipe open until the server ends it.
    socket.once("connect", () => socket.write(payload));
  });
}

async function request(path: string, payload: unknown): Promise<WireResponse> {
  return JSON.parse(await sendRawRequest(path, `${JSON.stringify(payload)}\n`)) as WireResponse;
}

const powershell = join(
  process.env.SystemRoot || "C:\\Windows",
  "System32",
  "WindowsPowerShell",
  "v1.0",
  "powershell.exe"
);

async function windowsPermissions(path: string, pipe = false) {
  const command = promisify(execFile)(
    powershell,
    [
      "-NoProfile",
      "-NonInteractive",
      "-Command",
      [
        "$ErrorActionPreference = 'Stop'",
        "$user = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value",
        ...(pipe
          ? [
              "$rights = [System.IO.Pipes.PipeAccessRights]::ReadData -bor [System.IO.Pipes.PipeAccessRights]::ReadPermissions",
              "$pipe = [System.IO.Pipes.NamedPipeClientStream]::new('.', $env:COMPOZY_PRIVATE_DIRECTORY, $rights, [System.IO.Pipes.PipeOptions]::None, [System.Security.Principal.TokenImpersonationLevel]::Anonymous, [System.IO.HandleInheritability]::None)",
              "try { $pipe.Connect(5000); $acl = $pipe.GetAccessControl() } finally { $pipe.Dispose() }",
            ]
          : [
              "$acl = if ([System.IO.Directory]::Exists($env:COMPOZY_PRIVATE_DIRECTORY)) { [System.IO.Directory]::GetAccessControl($env:COMPOZY_PRIVATE_DIRECTORY) } else { [System.IO.File]::GetAccessControl($env:COMPOZY_PRIVATE_DIRECTORY) }",
            ]),
        "$rules = $acl.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier])",
        "$owner = ($acl.GetOwner([System.Security.Principal.SecurityIdentifier])).Value",
        "$protected = $acl.AreAccessRulesProtected.ToString().ToLowerInvariant()",
        "$allowed = (@(foreach ($r in $rules) { '\"' + $r.IdentityReference.Value + '\"' })) -join ','",
        '[Console]::WriteLine(\'{"user":"\' + $user + \'","owner":"\' + $owner + \'","protected":\' + $protected + \',"allowed":[\' + $allowed + \']}\')',
      ].join("; "),
    ],
    {
      encoding: "utf8",
      env: { ...process.env, COMPOZY_PRIVATE_DIRECTORY: path },
      timeout: 10_000,
      windowsHide: true,
    }
  );
  command.child.stdin?.end();
  return JSON.parse((await command).stdout) as {
    user: string;
    owner: string;
    protected: boolean;
    allowed: string[];
  };
}

async function grantEveryoneRead(directory: string): Promise<void> {
  await promisify(execFile)(
    join(process.env.SystemRoot || "C:\\Windows", "System32", "icacls.exe"),
    [directory, "/grant", "*S-1-1-0:(OI)(CI)R"],
    { timeout: 10_000, windowsHide: true }
  );
}

// Invariant: the control channel accepts only the current owner token and keeps files, messages, and methods bounded.
describe("control server", () => {
  // The first PowerShell start loads .NET and gets an antivirus scan.
  // It is shared setup, not part of a test contract.
  beforeAll(async () => {
    if (process.platform !== "win32") return;
    const warmup = promisify(execFile)(
      powershell,
      ["-NoProfile", "-NonInteractive", "-Command", "exit 0"],
      { timeout: 60_000, windowsHide: true }
    );
    warmup.child.stdin?.end();
    await warmup;
  }, 60_000);

  it("Should rotate an owner-only token and authenticate a supported method", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-control-"));
    const socketPath = join(home, "app.sock");
    const tokenPath = join(home, "app.token");
    const errors: Error[] = [];
    let server: ControlServer | null = null;
    try {
      const first = await rotateControlToken(tokenPath);
      const second = await rotateControlToken(tokenPath);
      expect(first).not.toBe(second);
      expect((await readFile(tokenPath, "utf8")).trim()).toBe(second);
      server = await ControlServer.start(
        socketPath,
        second,
        async (method, params) => ({ method, params }),
        error => errors.push(error)
      );

      const authorized = await request(socketPath, {
        schema_version: 1,
        id: 7,
        token: second,
        method: "diagnose",
        params: {},
      });
      expect(authorized.result).toEqual({ method: "diagnose", params: {} });

      for (const candidate of [undefined, "wrong", first]) {
        const unauthorized = await request(socketPath, {
          schema_version: 1,
          id: 8,
          token: candidate,
          method: "diagnose",
          params: {},
        });
        expect(unauthorized.error?.code).toBe(
          candidate === undefined ? "app_control_invalid_request" : "app_control_unavailable"
        );
      }
      if (process.platform === "win32") {
        const pipeName = (await controlEndpoint(socketPath)).slice(9);
        const [permissions, pipe] = await Promise.all([
          windowsPermissions(home),
          windowsPermissions(pipeName, true),
        ]);
        expect(permissions.owner).toBe(permissions.user);
        expect(permissions.protected).toBe(true);
        expect(permissions.allowed.sort()).toEqual(
          [permissions.user, "S-1-5-18", "S-1-5-32-544"].sort()
        );
        expect(pipe.protected).toBe(true);
        expect(pipe.allowed).toEqual([pipe.user]);
      } else {
        expect((await stat(tokenPath)).mode & 0o777).toBe(0o600);
        expect((await stat(socketPath)).mode & 0o777).toBe(0o600);
        expect((await stat(home)).mode & 0o777).toBe(0o700);
        if (process.getuid) expect((await stat(socketPath)).uid).toBe(process.getuid());
      }
      expect(errors).toEqual([]);
    } finally {
      if (server) await server.close();
      await deleteControlToken(tokenPath);
      await rm(home, { recursive: true, force: true });
    }
  });

  it("Should keep a valid long-running diagnostic request connected", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-control-long-"));
    const socketPath = join(home, "app.sock");
    const token = await rotateControlToken(join(home, "app.token"));
    const server = await ControlServer.start(
      socketPath,
      token,
      async () => {
        await new Promise(resolve => setTimeout(resolve, 2_100));
        return { bundle_path: "/tmp/diagnostics.tar.gz", bytes: 12 };
      },
      () => undefined
    );
    try {
      const response = await request(socketPath, {
        schema_version: 1,
        id: 12,
        token,
        method: "export_diagnostics",
        params: { consent: true },
      });
      expect(response.result).toEqual({ bundle_path: "/tmp/diagnostics.tar.gz", bytes: 12 });
    } finally {
      await server.close();
      await rm(home, { recursive: true, force: true });
    }
  });

  it("Should refuse oversized and unknown-method requests", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-control-bounds-"));
    const socketPath = join(home, "app.sock");
    const token = await rotateControlToken(join(home, "app.token"));
    const server = await ControlServer.start(
      socketPath,
      token,
      async () => ({ ok: true }),
      () => undefined
    );
    try {
      const unknown = await request(socketPath, {
        schema_version: 1,
        id: 9,
        token,
        method: "retired.action",
        params: {},
      });
      expect(unknown.error?.code).toBe("app_control_unknown_method");

      const oversized = await request(socketPath, {
        schema_version: 1,
        id: 10,
        token,
        method: "diagnose",
        params: { value: "x".repeat(65 * 1024) },
      });
      expect(oversized.error?.code).toBe("app_control_invalid_request");

      const duplicate = `${JSON.stringify({ schema_version: 1, id: 11, token, method: "diagnose" })}\n${JSON.stringify({ schema_version: 1, id: 12, token, method: "diagnose" })}\n`;
      expect(
        (JSON.parse(await sendRawRequest(socketPath, duplicate)) as WireResponse).error?.code
      ).toBe("app_control_invalid_request");
    } finally {
      await server.close();
      await rm(home, { recursive: true, force: true });
    }
  });

  // Owner: control startup and private file boundary; canonical suite: control-server.test.ts.
  it.skipIf(process.platform !== "win32")(
    "Should repair recreated or exposed directories and invalid pipe discovery",
    async () => {
      const home = await mkdtemp(join(tmpdir(), "compozy-control-recreated-"));
      const tokenPath = join(home, "app.token");
      const socketPath = join(home, "app.sock");
      let server: ControlServer | null = null;
      try {
        await rotateControlToken(tokenPath);
        await rm(home, { recursive: true });
        await rotateControlToken(tokenPath);
        const permissions = await windowsPermissions(home);
        expect(permissions.protected).toBe(true);
        expect(permissions.allowed.sort()).toEqual(
          [permissions.user, "S-1-5-18", "S-1-5-32-544"].sort()
        );
        // Invariant: token rotation removes inherited access granted after initial protection.
        await grantEveryoneRead(home);
        expect((await windowsPermissions(home)).allowed).toContain("S-1-1-0");
        const token = await rotateControlToken(tokenPath);
        for (const path of [home, tokenPath]) {
          const repaired = await windowsPermissions(path);
          expect(repaired.allowed.sort()).toEqual(
            [repaired.user, "S-1-5-18", "S-1-5-32-544"].sort()
          );
        }
        await writeFile(socketPath, "corrupted discovery");
        server = await ControlServer.start(
          socketPath,
          token,
          async () => ({ recovered: true }),
          () => undefined
        );
        const response = await request(socketPath, {
          schema_version: 1,
          id: 1,
          token,
          method: "diagnose",
        });
        expect(response.result).toEqual({ recovered: true });
        await expect(
          ControlServer.start(
            socketPath,
            token,
            async () => ({}),
            () => undefined
          )
        ).rejects.toThrow("already listening");
      } finally {
        await server?.close();
        await rm(home, { recursive: true, force: true });
      }
    }
  );

  // Issue #2473: an ACL on the home reaches each worktree and removes the access of other programs.
  it.skipIf(process.platform !== "win32")(
    "Should protect only the control folder and never the home",
    async () => {
      const home = await mkdtemp(join(tmpdir(), "compozy-control-home-"));
      const paths = resolveDesktopPaths({ COMPOZY_HOME: home });
      const controlFolder = dirname(paths.appToken);
      const errors: unknown[] = [];
      let server: ControlServer | null = null;
      try {
        await grantEveryoneRead(home);
        const before = await windowsPermissions(home);
        await writeFileAtomic(paths.appRecord, "{}\n", 0o600);
        const token = await rotateControlToken(paths.appToken);
        server = await ControlServer.start(
          paths.appSocket,
          token,
          async () => ({ ready: true }),
          () => undefined
        );
        await publishLegacyControl(paths, error => errors.push(error));

        expect(errors).toEqual([]);
        expect(await windowsPermissions(home)).toEqual(before);
        const protectedPaths = [controlFolder, paths.appToken, join(home, "app.token")];
        for (const permissions of await Promise.all(
          protectedPaths.map(async path => await windowsPermissions(path))
        )) {
          expect(permissions.allowed.sort()).toEqual(
            [permissions.user, "S-1-5-18", "S-1-5-32-544"].sort()
          );
        }
        const response = await request(join(home, "app.sock"), {
          schema_version: 1,
          id: 1,
          token: (await readFile(join(home, "app.token"), "utf8")).trim(),
          method: "diagnose",
        });
        expect(response.result).toEqual({ ready: true });

        const changedAt = (await stat(controlFolder, { bigint: true })).ctimeNs;
        await ensurePrivateDirectory(controlFolder, true);
        expect((await stat(controlFolder, { bigint: true })).ctimeNs).toBe(changedAt);
      } finally {
        await server?.close();
        await rm(home, { recursive: true, force: true });
      }
    }
  );

  // A CLI of the previous release finds the Windows control files only in the home.
  it("Should copy the Windows control files to the home and remove the copies", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-control-legacy-"));
    const paths = resolveDesktopPaths({ COMPOZY_HOME: home }, "win32");
    const controlFolder = dirname(paths.appSocket);
    try {
      expect(controlFolder).toBe(join(home, "app"));
      await mkdir(controlFolder);
      await writeFile(paths.appSocket, "pipe\n");
      await writeFile(paths.appToken, "token\n");
      await writeFile(join(home, "app.sock"), "stale pipe\n");

      const errors: unknown[] = [];
      await publishLegacyControl(paths, error => errors.push(error));
      expect(errors).toEqual([]);
      expect(await readFile(join(home, "app.sock"), "utf8")).toBe("pipe\n");
      expect(await readFile(join(home, "app.token"), "utf8")).toBe("token\n");
      expect((await readdir(controlFolder)).sort()).toEqual(["app.sock", "app.token"]);

      await removeLegacyControl(paths);
      expect(await readdir(home)).toEqual(["app"]);

      // The app starts without the copies when it cannot write them.
      await rm(paths.appToken);
      await publishLegacyControl(paths, error => errors.push(error));
      expect(errors).toHaveLength(1);
      expect(await readdir(home)).toEqual(["app"]);
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  it.each(["darwin", "linux"] as const)(
    "Should keep the control files in the home on %s",
    platform => {
      const home = join(tmpdir(), "compozy-control-unix");
      expect(resolveDesktopPaths({ COMPOZY_HOME: home }, platform)).toMatchObject({
        appSocket: join(home, "app.sock"),
        appToken: join(home, "app.token"),
        legacyControl: null,
      });
    }
  );

  it("Should compare token bytes without accepting length or content differences", () => {
    expect(tokenMatches("abc", "abc")).toBe(true);
    expect(tokenMatches("abc", "abd")).toBe(false);
    expect(tokenMatches("abc", "abcd")).toBe(false);
    expect(tokenMatches("abc", null)).toBe(false);
  });

  it.skipIf(process.platform === "win32")(
    "Should refuse an insecure control directory before binding",
    async () => {
      const home = await mkdtemp(join(tmpdir(), "compozy-control-mode-"));
      await chmod(home, 0o755);
      try {
        await expect(
          ControlServer.start(
            join(home, "app.sock"),
            "token",
            async () => ({}),
            () => undefined
          )
        ).rejects.toThrow("0700");
      } finally {
        await rm(home, { recursive: true, force: true });
      }
    }
  );

  // The runtime accepts a home on another disk through a link, so the app must accept it too.
  it.skipIf(process.platform === "win32")(
    "Should serve a home that is a symbolic link to a private directory only",
    async () => {
      const root = await mkdtemp(join(tmpdir(), "compozy-control-link-"));
      const disk = join(root, "disk");
      const home = join(root, "home");
      const socketPath = join(home, "app.sock");
      const start = async () =>
        await ControlServer.start(
          socketPath,
          "token",
          async method => ({ method }),
          () => undefined
        );
      let server: ControlServer | null = null;
      try {
        await mkdir(disk, { mode: 0o700 });
        await symlink(disk, home);
        server = await start();
        const answer = await request(socketPath, {
          schema_version: 1,
          id: 1,
          token: "token",
          method: "diagnose",
          params: {},
        });
        expect(answer.result).toEqual({ method: "diagnose" });
        await server.close();
        server = null;
        expect(await readdir(disk)).toEqual([]);

        await chmod(disk, 0o755);
        await expect(start()).rejects.toThrow("0700");
      } finally {
        await server?.close();
        await rm(root, { recursive: true, force: true });
      }
    }
  );
});
