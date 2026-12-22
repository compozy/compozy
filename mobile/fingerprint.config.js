// @ts-check
const { alertTexts } = require("./modules/compozy-bridge/plugin/alertText");

/**
 * EAS fingerprint configuration. The runtime version of every build is the
 * native fingerprint (app.config.ts), so an OTA update only reaches binaries
 * with the same native code.
 *
 * @type {import('@expo/fingerprint').Config}
 */
module.exports = {
  // Hash native module sources, not their package versions only.
  nativeModuleSourceType: "files",
  // The Go sources of the bridge. Its built bindings exist on the build machine only, so they
  // cannot be part of the hash.
  extraSources: [
    ...["../sdk/mobilebridge", "../internal/remoteclient", "../internal/remoteproto"].map(
      filePath => ({ type: "dir", filePath, reasons: ["mobilebridge"] })
    ),
    // The config plugin copies the words of notifications into the native projects.
    {
      type: "contents",
      id: "compozyAlertText",
      contents: JSON.stringify(alertTexts()),
      reasons: ["compozyAlertText"],
    },
  ],
  ignorePaths: [
    // Storybook, tests, and theme scripts never reach native code.
    ".rnstorybook/**",
    "scripts/**",
    "jest/**",
    "**/__tests__/**",
    "../sdk/mobilebridge/interop/**",
    "../sdk/mobilebridge/build/**",
    "**/*_test.go",
    "modules/compozy-bridge/ios/Frameworks/**",
    "modules/compozy-bridge/android/libs/**",
  ],
};
