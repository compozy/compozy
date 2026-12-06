import { join, resolve } from "node:path";

import { runtimeExecutableName } from "./home";

export interface DesktopResourcePaths {
  bundle: string;
  manifest: string;
  page: string;
  icon: string;
  bootPreload: string;
  productPreload: string;
}

export function resolveDesktopResourcePaths(options: {
  isPackaged: boolean;
  resourcesPath: string;
  moduleDir: string;
  bundleRootEnv?: string | undefined;
}): DesktopResourcePaths {
  const packagedRoot = options.resourcesPath;
  const bundleRoot = options.bundleRootEnv?.trim()
    ? resolve(options.bundleRootEnv)
    : join(packagedRoot, "runtime");
  return {
    bundle: join(bundleRoot, runtimeExecutableName()),
    manifest: join(bundleRoot, "runtime-manifest.json"),
    page: options.isPackaged
      ? join(packagedRoot, "pages", "boot.html")
      : join(options.moduleDir, "pages", "boot.html"),
    icon: options.isPackaged
      ? join(packagedRoot, "icon.png")
      : resolve(options.moduleDir, "..", "build", "icon.png"),
    bootPreload: join(options.moduleDir, "boot-preload.cjs"),
    productPreload: join(options.moduleDir, "product-preload.cjs"),
  };
}
