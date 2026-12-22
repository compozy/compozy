import { isRunningInExpoGo } from "expo";

import type { CompozyDataSource } from "./data-source";
import { createFixtureDataSource, fixtureOptionsFromEnv } from "./fixture-data-source";

/**
 * The one place that selects the data of the app: the native bridge in every build of the app, and
 * fixtures in Expo Go, which does not include `compozy-bridge`. Stories and tests take their data
 * from props or fixtures, and never import this file.
 */
export function createAppDataSource(): CompozyDataSource {
  if (isRunningInExpoGo()) return createFixtureDataSource(fixtureOptionsFromEnv());
  // A static import would load the native module in Expo Go and crash the app.
  const native =
    require("@/platform/native-data-source") as typeof import("@/platform/native-data-source");
  return native.createNativeDataSource();
}
