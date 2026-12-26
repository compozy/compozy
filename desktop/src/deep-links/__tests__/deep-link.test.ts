import { enableShortcutPortal, sandboxAlert, sandboxWarning } from "../../window/linux-desktop";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { chmod, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";

import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";

import {
  LINUX_MIME_REGISTRATION_TIMEOUT_MS,
  linuxDesktopEntry,
  linuxDesktopIconTarget,
  registerLinuxDesktop,
} from "../linux-registration";

import { DeepLinkQueue, lastDeepLink, parseDeepLink, productNavigationURL } from "../deep-link";

// Invariant: only absolute, hostless product paths reach the renderer, never an API document, and a pre-ready burst is last-wins exactly once.
// Owner: desktop deep-link boundary. Canonical suite: deep-link.test.ts.
describe("deep-link policy", () => {
  it("Should accept product paths and preserve their query", () => {
    expect(parseDeepLink("compozyos://open/sessions/abc?tab=logs")).toEqual({
      kind: "product",
      path: "/sessions/abc?tab=logs",
    });
  });

  it.each([
    "compozyos://open/http://evil.com",
    "compozyos://open//evil.com/x",
    "compozyos://open/../etc",
    "compozyos://open/%2e%2e/etc",
    "compozyos://open/..%5c..%5cetc",
    // The URL parser removes the tab, so the path would become the host "evil.com".
    "compozyos://open/%09/evil.com/x",
    "compozyos://open/api/status",
    "compozyos://open/%61pi/status?format=json",
    "compozyos://open/%2561pi/status",
    "https://example.com/sessions/abc",
  ])("Should reject hostile target %s to the default view", input => {
    expect(parseDeepLink(input)).toEqual({ kind: "default" });
  });

  it("Should hold the latest link until readiness and consume it once", () => {
    const queue = new DeepLinkQueue();
    queue.push("compozyos://open/sessions/first");
    queue.push("compozyos://open/sessions/last");
    expect(queue.take()).toBeNull();
    expect(queue.setReady()).toBe("/sessions/last");
    expect(queue.take()).toBeNull();
  });

  it("Should carry an explicit default-view intent without changing product paths", () => {
    expect(productNavigationURL("http://127.0.0.1:2123", "/")).toBe(
      "http://127.0.0.1:2123/?_compozy_desktop_default=1"
    );
    expect(productNavigationURL("http://127.0.0.1:2123", "/tasks?state=open")).toBe(
      "http://127.0.0.1:2123/tasks?state=open"
    );
  });

  it("Should extract only the last deep-link argument", () => {
    expect(
      lastDeepLink(["app", "compozyos://open/tasks/first", "--flag", "compozyos://open/tasks/last"])
    ).toBe("compozyos://open/tasks/last");
  });
});

// Invariant: the Linux URI association launches the installed executable with the original URL.
// Owner: desktop protocol registration. Canonical suite: deep-link.test.ts.
describe("Linux URI registration", () => {
  it("Should declare the scheme and launch the current executable directly", () => {
    const entry = linuxDesktopEntry("/home/user/Applications/Compozy OS.AppImage", "1.2.3");
    expect(entry).toContain('Exec="/home/user/Applications/Compozy OS.AppImage" %u\n');
    expect(entry).toContain("MimeType=x-scheme-handler/compozyos;\n");
    expect(entry).toContain("X-AppImage-Version=1.2.3\n");
    expect(entry).not.toContain("app open");
  });
  it("Should write the launcher description in the desktop language", () => {
    const preference = getLocalePreference();
    const entry = () => linuxDesktopEntry("/tmp/CompozyOS.AppImage", "1.2.3");
    try {
      setLocalePreference("en");
      expect(entry()).toContain("Comment=CompozyOS Electron desktop shell\n");
      setLocalePreference("pt-BR");
      expect(entry()).toContain("Comment=Aplicativo do CompozyOS para desktop em Electron\n");
    } finally {
      setLocalePreference(preference);
    }
  });

  it("Should escape executable field codes and reject new entry injection", () => {
    expect(linuxDesktopEntry('/tmp/a%u"$.AppImage', "1.2.3")).toContain(
      String.raw`a%%u\\"\\$.AppImage`
    );
    expect(() => linuxDesktopEntry("/tmp/a\nExec=other", "1.2.3")).toThrow("Invalid desktop entry");
  });

  it.skipIf(process.platform === "win32")(
    "Should install the hicolor dock icon alongside the Wayland desktop ID",
    async () => {
      const dir = await mkdtemp(join(tmpdir(), "compozy-icon-"));
      try {
        const iconSource = join(dir, "source.png");
        await writeFile(iconSource, "png-bytes");
        const xdgMime = join(dir, "xdg-mime");
        await writeFile(xdgMime, `#!/bin/sh\nexit 0\n`);
        await chmod(xdgMime, 0o755);
        vi.stubEnv("PATH", dir + delimiter + (process.env.PATH ?? ""));
        const legacy = join(dir, "applications", "compozyos.desktop");
        await mkdir(join(dir, "applications"));
        await writeFile(legacy, "[Desktop Entry]\nName=Old launcher\n");
        await registerLinuxDesktop("/tmp/CompozyOS.AppImage", "1.2.3", dir, iconSource);
        const installedIcon = await readFile(linuxDesktopIconTarget(dir), "utf8");
        expect(installedIcon).toBe("png-bytes");
        const desktopEntry = await readFile(
          join(dir, "applications", "com.compozy.os.desktop"),
          "utf8"
        );
        expect(desktopEntry).toContain("Icon=compozyos\n");
        expect(desktopEntry).toContain("StartupWMClass=compozyos\n");
        expect(desktopEntry).not.toContain("NoDisplay=true");
        const previous = await readFile(legacy, "utf8");
        const mainGroup = previous.split(/^\[/mu)[1];
        expect(mainGroup).toMatch(/^Desktop Entry\]/u);
        expect(mainGroup).toMatch(/^NoDisplay=true$/mu);
      } finally {
        vi.unstubAllEnvs();
        await rm(dir, { recursive: true, force: true });
      }
    }
  );

  it.skipIf(process.platform === "win32")(
    "Should still run xdg-mime default when copying the dock icon fails",
    async () => {
      const dir = await mkdtemp(join(tmpdir(), "compozy-icon-fail-"));
      try {
        const marker = join(dir, "xdg-mime-ran");
        const xdgMime = join(dir, "xdg-mime");
        await writeFile(xdgMime, `#!/bin/sh\necho ok > ${JSON.stringify(marker)}\nexit 0\n`);
        await chmod(xdgMime, 0o755);
        vi.stubEnv("PATH", dir + delimiter + (process.env.PATH ?? ""));
        // Passing a directory as iconSourcePath makes copyFile fail while existsSync is true.
        const iconErrors: unknown[] = [];
        await registerLinuxDesktop("/tmp/CompozyOS.AppImage", "1.2.3", dir, dir, error => {
          iconErrors.push(error);
        });
        expect((await readFile(marker, "utf8")).trim()).toBe("ok");
        expect(iconErrors).toHaveLength(1);
      } finally {
        vi.unstubAllEnvs();
        await rm(dir, { recursive: true, force: true });
      }
    }
  );
});

// Invariant: MIME registration terminates a stalled child and releases startup within a bounded time.
// Owner: desktop protocol registration. Canonical suite: deep-link.test.ts.
describe.skipIf(process.platform === "win32")("stalled Linux MIME registration", () => {
  let directory: string | undefined;
  let childPID: number | undefined;
  let registration: PromiseSettledResult<void>;
  let childStopped = false;

  // Arrange a real stalled process that ignores SIGTERM. Production defaults to 5,000ms;
  // capture the child PID from the parent handle so scheduling jitter never races a PID file,
  // and inject a shorter startup-tolerant deadline so SIGKILL enforcement runs without sleeping 5s.
  beforeAll(async () => {
    directory = await mkdtemp(join(tmpdir(), "compozy-mime-"));
    const executable = join(directory, "xdg-mime");
    await writeFile(
      executable,
      `#!/bin/sh
trap '' TERM
exec sleep 60
`
    );
    await chmod(executable, 0o755);
    vi.stubEnv("PATH", directory + delimiter + (process.env.PATH ?? ""));
    [registration] = await Promise.allSettled([
      registerLinuxDesktop("/tmp/CompozyOS.AppImage", "1.2.3", directory, undefined, undefined, {
        timeoutMs: 400,
        onSpawn: pid => {
          childPID = pid;
        },
      }),
    ]);
  });

  afterAll(async () => {
    vi.unstubAllEnvs();
    if (!directory) return;
    try {
      if (!childStopped && childPID !== undefined) {
        process.kill(childPID, "SIGKILL");
      }
    } catch (error) {
      const code = (error as NodeJS.ErrnoException).code;
      if (code !== "ESRCH") throw error;
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  });

  it("Should terminate a stalled MIME registration process", () => {
    expect(LINUX_MIME_REGISTRATION_TIMEOUT_MS).toBe(5_000);
    expect(registration).toMatchObject({
      status: "rejected",
      reason: { killed: true, signal: "SIGKILL" },
    });
    expect(childPID).toBeTypeOf("number");
    expect(childPID).toBeGreaterThan(0);
    if (typeof childPID !== "number") {
      throw new Error("expected stalled MIME registration child PID");
    }
    const pid = childPID;
    expect(() => process.kill(pid, 0)).toThrowError(expect.objectContaining({ code: "ESRCH" }));
    childStopped = true;
  });
});

it.each([
  { e2eBuild: false, runner: "1" },
  { e2eBuild: true, runner: "0" },
])("keeps the native sandbox warning for %o", ({ e2eBuild, runner }) => {
  const dialog = { showErrorBox: vi.fn() };
  vi.stubEnv("COMPOZY_DESKTOP_E2E", runner);
  try {
    sandboxAlert(dialog, e2eBuild)("Title", "Detail");
    expect(dialog.showErrorBox).toHaveBeenCalledWith("Title", "Detail");
  } finally {
    vi.unstubAllEnvs();
  }
});

it("preserves existing Chromium features and warns only when the sandbox is off", () => {
  const command = {
    getSwitchValue: () => "Existing",
    appendSwitch: vi.fn(),
    hasSwitch: vi.fn((name: string) => name === "no-sandbox"),
  };
  enableShortcutPortal(command);
  expect(command.appendSwitch).toHaveBeenCalledWith(
    "enable-features",
    "Existing,GlobalShortcutsPortal"
  );
  expect(sandboxWarning(command)?.detail).toContain("AppArmor");
  expect(sandboxWarning({ hasSwitch: () => false })).toBeUndefined();
});
