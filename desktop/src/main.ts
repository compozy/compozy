import { configureWayland, prepareLinuxDesktop, sandboxAlert } from "./window/linux-desktop";

import { randomUUID } from "node:crypto";
import { mkdir } from "node:fs/promises";
import { performance } from "node:perf_hooks";
import { join } from "node:path";

import {
  app,
  dialog,
  globalShortcut,
  ipcMain,
  nativeImage,
  nativeTheme,
  session,
  shell,
  systemPreferences,
} from "electron";

import { BootstrapRunner } from "./bootstrap/bootstrap-runner";
import { createDesktopCommandLineTool } from "./cli/electron-command-line-tool";
import type { DesktopBuildChannel } from "./release/build-channel";
import { waitForE2EProductReady } from "./bootstrap/e2e-product-ready";
import type { RuntimeHealthMonitor } from "./bootstrap/runtime-health-monitor";
import { monitorProductRuntime } from "./bootstrap/runtime-reconnect";
import { bootstrapSnapshot } from "./boot/bootstrap-state";
import { createBootControl } from "./boot/boot-control";
import { refuseClientCertificates } from "./browser/client-certificate";
import { cookieEncryptionActive } from "./browser/cookie-encryption";
import { onDownloadError } from "./browser/native-download";
import { createControlHandler } from "./control/control-handler";
import { ControlMethodError } from "./control/control-contract";
import { ControlServer } from "./control/control-server";
import { deleteControlToken, rotateControlToken } from "./control/control-token";
import { publishLegacyControl, removeLegacyControl } from "./control/legacy-control";
import {
  parseDeepLink,
  productDeepLink,
  DeepLinkQueue,
  lastDeepLink,
} from "./deep-links/deep-link";
import { registerProtocol } from "./deep-links/register-protocol";
import { monitorProcessPerformance } from "./diagnostics/process-performance";
import { exportDiagnostics } from "./diagnostics/export-diagnostics";
import { MINIMUM_RUNTIME } from "./generated/build-config";
import { resolveDesktopPaths } from "./home";
import { DesktopLogger } from "./logging/desktop-logger";
import { logProcessErrors } from "./logging/process-errors";
import { ShutdownSteps } from "./logging/shutdown-steps";
import { resolveDesktopResourcePaths } from "./resources";
import { AppStatePublisher, readPackageType, watchSessionEnd } from "./state/app-state";
import { bootstrapFailure, startFailure } from "./boot/desktop-failure";
import { AttentionBadge } from "./product/attention-badge";
import { electronDirectoryDialog } from "./product/directory-dialog";
import { createElectronFileOpener } from "./product/electron-file-opener";
import { ProductBridgeController } from "./product/product-bridge-controller";
import { desktopShortcuts } from "./shortcuts/electron-global-shortcut";
import { AppUpdateConsumer } from "./update/app-update-consumer";
import { ElectronUpdateInstaller } from "./update/electron-installer";
import { isPackageInstallRefusal } from "./update/electron-installer-policy";
import { OperationWatcher } from "./update/operation-watcher";
import { UpdateTransitionClient } from "./update/transition-client";
import { TrayStatus } from "./window/tray-status";
import { BootWindow } from "./window/boot-window";
import { ProductWindow } from "./window/product-window";
import { operatorQuit, updateRestart } from "./window/unload-prompt";
import { DesktopLocale } from "./window/desktop-locale";
import { deviceKeySetup } from "./window/device-keys";
import { WindowTheme } from "./window/window-theme";
import { recoveryPresentation, type WindowPresentation } from "./window/window-presentation";
import { applyDefaultDenyPermissions, removeDebugSwitches } from "./window/security";
import { configureDiskCache, trimOversizedDiskCache } from "./window/cache-policy";
import { installApplicationMenu } from "./window/application-menu";

declare const __COMPOZY_DESKTOP_E2E_BUILD__: boolean;
declare const __COMPOZY_RELEASE_CHANNEL__: DesktopBuildChannel;

const paths = resolveDesktopPaths();
const bootId = randomUUID();
const processStartedAt = new Date(performance.timeOrigin);
const links = new DeepLinkQueue();
const logger = new DesktopLogger(paths.desktopLog, bootId);
logProcessErrors(app, logger);
const windowPresentation: WindowPresentation =
  process.env.COMPOZY_DESKTOP_E2E === "1" && process.env.COMPOZY_DESKTOP_E2E_FOREGROUND !== "1"
    ? "inactive"
    : "foreground";
let product: ProductWindow | null = null;
let boot: BootWindow | null = null;
let controlServer: ControlServer | null = null;
let operationWatcher: OperationWatcher | null = null;
let updateConsumer: AppUpdateConsumer | null = null;
let stopProcessMonitor: (() => void) | undefined;
let runtimeMonitor: RuntimeHealthMonitor | null = null;
let publisher: AppStatePublisher | null = null;
let productBridge: ProductBridgeController | null = null;
let cleanupPromise: Promise<void> | null = null;
let cleanupComplete = false;
const restart = updateRestart(
  () => product,
  cleanup,
  () => app.releaseSingleInstanceLock()
);
const bootstrapAbort = new AbortController();
let bootstrapFlow: Promise<void> | null = null;
const commandLineTool = createDesktopCommandLineTool(paths, logger, __COMPOZY_DESKTOP_E2E_BUILD__);
void cookieEncryptionActive().catch(error => logger.error("read the Electron fuses", error));

if (app.isPackaged && !__COMPOZY_DESKTOP_E2E_BUILD__) {
  removeDebugSwitches(app.commandLine);
}

const wayland = configureWayland(app.commandLine);
app.setPath("userData", join(paths.home, "electron"));
configureDiskCache(app.commandLine);
refuseClientCertificates(app);
onDownloadError(error => logger.error("browser download", error));
app.on("open-url", (event, url) => {
  event.preventDefault();
  links.push(url);
  product?.focus();
});

watchSessionEnd(
  app,
  () => publisher,
  error => logger.error("record Windows session end", error)
);

/** Cancels and drains bootstrap before releasing shell resources for quit or installer handoff. */
async function cleanup(): Promise<void> {
  if (cleanupPromise) return await cleanupPromise;
  cleanupPromise = (async () => {
    bootstrapAbort.abort();
    stopProcessMonitor?.();
    const steps = new ShutdownSteps(logger);
    try {
      await steps.run("bootstrap", async () => {
        await bootstrapFlow;
      });
      await steps.run("window state", async () => await product?.flushState());
      await steps.run("product bridge", () => productBridge?.unregister());
      await steps.run("operation watcher", () => operationWatcher?.stop());
      await steps.run("update consumer", () => updateConsumer?.stop());
      await steps.run("runtime monitor", () => runtimeMonitor?.stop());
      await steps.run("control server", async () => {
        if (controlServer) await controlServer.close();
      });
      await steps.run("control token", async () => await deleteControlToken(paths.appToken));
      await steps.run("legacy control", async () => await removeLegacyControl(paths));
      // Shell resources are drained; a stuck renderer must not hold the final quit handshake.
      const productClosed = await steps.run("product window", async () => await product?.close());
      if (productClosed) {
        await steps.run("clean marker", async () => await publisher?.markCleanShutdown());
      }
      await steps.finish();
    } finally {
      cleanupComplete = true;
    }
  })();
  return await cleanupPromise;
}

async function quitCleanly(): Promise<void> {
  try {
    await cleanup();
  } catch (error) {
    logger.error("clean desktop shutdown", error);
  }
  if (!restart.ownsQuit()) app.quit();
}

/** Cmd+Q, the app menu Quit, the boot window Quit and an OS quit ask the product page first. */
const requestQuit = operatorQuit(() => (cleanupPromise ? null : product), quitCleanly, logger);

/** Initializes the shell and permits verified staged updates before runtime readiness. */
async function start(): Promise<void> {
  await mkdir(paths.home, { recursive: true, mode: 0o700 });
  // Before any window: native chrome, backgrounds and every renderer's
  // prefers-color-scheme follow the renderer's last reported theme.
  const windowTheme = new WindowTheme({
    nativeTheme,
    path: join(paths.home, "desktop-theme.json"),
  });
  let tray: TrayStatus | undefined;
  const configureDeviceKeys = await deviceKeySetup(app, logger);
  const menu = () => {
    configureDeviceKeys();
    installApplicationMenu(() => product, commandLineTool?.install);
    tray?.refresh();
  };
  const locale = new DesktopLocale(join(paths.home, "desktop-locale.json"), menu);
  await Promise.all([windowTheme.load(), locale.load(app.getPreferredSystemLanguages())]);
  const resources = resolveDesktopResourcePaths({
    isPackaged: app.isPackaged,
    resourcesPath: process.resourcesPath,
    moduleDir: __dirname,
    bundleRootEnv: process.env.COMPOZY_DESKTOP_BUNDLE_ROOT,
  });
  if (process.platform === "linux" && app.isPackaged) {
    await prepareLinuxDesktop(
      resources.icon,
      app.getVersion(),
      app.commandLine,
      sandboxAlert(dialog, __COMPOZY_DESKTOP_E2E_BUILD__),
      (message, error) => logger.error(message, error)
    );
  }
  const shortcutPolicy = desktopShortcuts(
    globalShortcut,
    systemPreferences,
    () => product,
    wayland,
    __COMPOZY_DESKTOP_E2E_BUILD__
  );
  tray = new TrayStatus({
    icon: resources.icon,
    product: () => product,
    showBoot: () => boot?.show() ?? false,
    quit: requestQuit,
    error: error => logger.error("desktop tray", error),
    signal: bootstrapAbort.signal,
  });
  const attentionBadge = new AttentionBadge(app, process.platform, nativeImage, tray.update);
  productBridge = new ProductBridgeController({
    ipcMain,
    shortcuts: shortcutPolicy,
    locale,
    theme: windowTheme,
    directories: electronDirectoryDialog,
    files: createElectronFileOpener({
      origin: () => product?.current()?.origin ?? null,
      log: (message, fields) => logger.info(message, fields),
    }),
    badge: attentionBadge,
    reveal: () => product?.focus(),
    productTarget: () => product?.current() ?? null,
  });
  productBridge.register();
  const packageType = await readPackageType(process.resourcesPath);
  const statePublisher = await AppStatePublisher.create({
    path: paths.appRecord,
    appVersion: app.getVersion(),
    channel: __COMPOZY_RELEASE_CHANNEL__,
    packageType,
    startedAt: processStartedAt,
    bootId,
    startupMarker: paths.startupMarker,
    onPublished: snapshot => boot?.render(snapshot),
    onApplied: snapshot => attentionBadge.follow(snapshot.state),
  });
  publisher = statePublisher;
  /** Shows the boot window, reopening it (it presents itself on load) after the product closed it. */
  function showBootWindow(): void {
    if (boot && !boot.isDestroyed()) return;
    boot = new BootWindow({
      pagePath: resources.page,
      preloadPath: resources.bootPreload,
      iconPath: resources.icon,
      presentation: recoveryPresentation(product?.current()?.window, windowPresentation),
      theme: windowTheme,
      snapshot: statePublisher.snapshot(),
      onError: error => logger.error("load boot window", error),
    });
  }
  showBootWindow();
  menu();
  await statePublisher.publish({ state: "resolving" });

  const controlHandler = createControlHandler(statePublisher, {
    navigate: async path => {
      const target = parseDeepLink(productDeepLink(path));
      if (target.kind !== "product") {
        throw new ControlMethodError("invalid_target_path", "The product path is invalid.");
      }
      links.push(productDeepLink(target.path));
      product?.focus();
      boot?.show();
      return target.path;
    },
    retry: async () => await runBootstrap(),
    exportDiagnostics: async () =>
      await exportDiagnostics({
        home: paths.home,
        logs: paths.logs,
        report: statePublisher.diagnosticReport(),
      }),
  });
  // Only the CLI uses this channel, so the app opens its product without it.
  try {
    const token = await rotateControlToken(paths.appToken);
    controlServer = await ControlServer.start(paths.appSocket, token, controlHandler, error => {
      logger.error("serve app control request", error);
    });
    await publishLegacyControl(paths, error => logger.error("publish legacy control", error));
  } catch (error) {
    logger.error("start app control channel", error);
  }
  const openLogs = async () => await shell.openPath(paths.logs);
  const bootControl = createBootControl({
    bootPage: () => boot?.page() ?? null,
    openLogs,
    openConfig: async () => await shell.openPath(paths.config),
    openExternal: async url => await shell.openExternal(url),
    targetVersion: () => statePublisher.snapshot().to_version,
    quit: () => {
      if (!restart.ownsQuit()) void requestQuit();
    },
    forward: async (method, params) => await controlHandler(method, params),
  });
  ipcMain.handle("boot:control", bootControl);

  const runner = new BootstrapRunner({
    bundlePath: resources.bundle,
    manifestPath: resources.manifest,
    logPath: paths.bootstrapLog,
    minimumRuntime: MINIMUM_RUNTIME,
    appVersion: app.getVersion(),
    channel: __COMPOZY_RELEASE_CHANNEL__,
    bootId,
    // The update consumer also runs the bundled binary, so it starts only after the check.
    onVerified: () => startUpdateConsumer(statePublisher),
  });
  /** Serializes bootstrap attempts and prevents new work after shutdown begins. */
  async function runBootstrap(): Promise<void> {
    if (bootstrapAbort.signal.aborted) return;
    if (bootstrapFlow) return await bootstrapFlow;
    bootstrapFlow = runBootstrapAttempt();
    try {
      await bootstrapFlow;
    } finally {
      bootstrapFlow = null;
    }
  }

  /** Verifies the bundle, observes runtime boot, and publishes a window only while the shell is active. */
  async function runBootstrapAttempt(): Promise<void> {
    try {
      const runtime = await runner.run(async event => {
        if (bootstrapAbort.signal.aborted) return;
        await statePublisher.publish(
          bootstrapSnapshot(event, paths.bootstrapLog, statePublisher.snapshot())
        );
      }, bootstrapAbort.signal);
      if (bootstrapAbort.signal.aborted) return;
      applyDefaultDenyPermissions(session.defaultSession, runtime.origin);
      await statePublisher.setRuntime(runtime.version, runtime.owned);
      if (bootstrapAbort.signal.aborted) return;
      runtimeMonitor?.stop();
      stopProcessMonitor?.();
      // One monitor follows one resolved runtime, however many windows a page crash replaces.
      const monitor = monitorProductRuntime(runtime, {
        stopped: () => bootstrapAbort.signal.aborted,
        publish: async snapshot => await statePublisher.publish(snapshot),
        reloadProduct: async () => (await product?.reload()) ?? false,
        productLoaded: () => product?.isLoaded() ?? false,
        productFailed: () => product?.isFailed() ?? false,
        followVersion: async version => await statePublisher.setRuntime(version, runtime.owned),
        home: paths.home,
        showBoot: showBootWindow,
        renderBoot: snapshot => boot?.render(snapshot),
        closeProduct: async () => {
          const current = product;
          product = null;
          const route = current?.route();
          try {
            await current?.discard();
          } finally {
            if (route) links.push(productDeepLink(route));
          }
        },
        resolveRuntime: runBootstrap,
        logger,
        logPath: paths.desktopLog,
      });
      runtimeMonitor = monitor;
      const candidate = new ProductWindow({
        origin: runtime.origin,
        windowStatePath: paths.windowState,
        preloadPath: resources.productPreload,
        iconPath: resources.icon,
        // The operator can activate the boot window during initial startup or recovery.
        presentation: () =>
          boot && !boot.isDestroyed() ? boot.presentation() : windowPresentation,
        onClose: (window, event) => void tray?.onClose(window, event),
        links,
        theme: windowTheme,
        onReady: async () => {
          if (bootstrapAbort.signal.aborted) return;
          await statePublisher.publish({
            state: "product",
            origin: runtime.origin,
            owned: runtime.owned,
          });
        },
        openLogs,
        onQuit: () => void requestQuit(),
        onError: error => logger.error("product window", error),
      });
      product = candidate;
      await waitForE2EProductReady(bootstrapAbort.signal);
      if (bootstrapAbort.signal.aborted) return;
      await candidate.create(bootstrapAbort.signal);
      if (bootstrapAbort.signal.aborted || product !== candidate || !candidate.current()) return;
      monitor.start();
      stopProcessMonitor = monitorProcessPerformance(runtime.origin, () => app.getAppMetrics());
      boot?.close();
      commandLineTool?.firstRun();
    } catch (error) {
      if (bootstrapAbort.signal.aborted) return;
      logger.error("bootstrap runtime", error);
      const terminal = statePublisher.snapshot();
      if (terminal.state === "error" || terminal.state === "skew") {
        // A failed write may have applied a terminal state without rendering it.
        boot?.render(terminal);
      } else {
        const failure = bootstrapFailure(error, paths);
        // The boot window shows Try again even when the app record cannot be written.
        boot?.render(failure);
        try {
          await statePublisher.publish(failure);
        } catch (publishError) {
          logger.error("publish bootstrap failure", publishError);
        }
      }
      showBootWindow();
    }
  }

  /** Starts one staged-update watcher after packaged runtime integrity has been established. */
  function startUpdateConsumer(state: AppStatePublisher): void {
    if (operationWatcher) return;
    updateConsumer = new AppUpdateConsumer({
      currentVersion: app.getVersion(),
      transitions: new UpdateTransitionClient(resources.bundle),
      confirmRestart: restart.confirmRestart,
      installer: new ElectronUpdateInstaller({
        prepareForRestart: restart.prepareForRestart,
        onFeedFallback: error => logger.error("read app update feed", error),
        packageType,
      }),
      onError: error => {
        logger.error("consume app update operation", error);
        const accepted = restart.releaseAfterError();
        // A refused package install ran before the restart was confirmed; the app keeps running.
        const keepRunning = isPackageInstallRefusal(error);
        if ((accepted && !keepRunning) || cleanupPromise) void quitCleanly();
      },
    });
    operationWatcher = new OperationWatcher({
      path: paths.operation,
      pollIntervalMs: 2_000,
      onOperation: async operation => {
        await state.setOperation(operation);
        return (await updateConsumer?.handle(operation)) ?? false;
      },
      onError: error => logger.error("watch app update operation", error),
    });
    operationWatcher.start();
  }

  await runBootstrap();
}

registerProtocol();
if (process.platform === "win32") app.setAppUserModelId("com.compozy.os");

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on("second-instance", (_event, argv) => {
    const link = lastDeepLink(argv);
    if (link) links.push(link);
    product?.focus();
    boot?.show();
  });
  const launchLink = lastDeepLink(process.argv);
  if (launchLink) links.push(launchLink);
  void app
    .whenReady()
    .then(async () => {
      applyDefaultDenyPermissions(session.defaultSession);
      void trimOversizedDiskCache(session.defaultSession).catch(error => {
        logger.error("trim desktop HTTP cache", error);
      });
      await start();
    })
    .catch(error => {
      logger.error("start desktop shell", error);
      // A quit during the start can end here too, and it needs no message. An E2E run has no
      // operator to close one.
      if (!cleanupPromise && process.env.COMPOZY_DESKTOP_E2E !== "1") {
        const { title, content } = startFailure(error, paths.desktopLog);
        dialog.showErrorBox(title, content);
      }
      app.quit();
    });
  app.on("window-all-closed", () => {
    if (!restart.ownsQuit()) void quitCleanly();
  });
  app.on("before-quit", event => {
    if (cleanupComplete) return;
    event.preventDefault();
    if (!restart.ownsQuit()) void requestQuit();
  });
}
