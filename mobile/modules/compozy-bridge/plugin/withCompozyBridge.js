// Expo config plugin for compozy-bridge.
//
// iOS: Sign in with Apple, the associated domain for the sign-in callback (`webcredentials` for the
// ASWebAuthenticationSession https callback, `applinks` for universal links), Keychain access
// groups (the second one is shared with the Notification Service Extension for the push key),
// Info.plist settings read by BridgeConfig.swift, the extension itself
// (withNotificationService.js), and the titles of notifications in each language (alertText.js).
// Android: App Link intent filter for the sign-in callback, manifest meta-data read by
// BridgeConfig, backups off (EncryptedSharedPreferences cannot restore without its Keystore key),
// the gomobile AAR linked into the app, and the words of notifications as an asset (alertText.js).
//
// Options (all optional):
//   cloudOrigin   Compozy Cloud origin. Default: EXPO_PUBLIC_COMPOZY_CLOUD_URL or https://cloud.compozy.com
//   redirectURI   Universal/App Link that receives the sign-in callback. Default:
//                 EXPO_PUBLIC_COMPOZY_AUTH_REDIRECT_URI or https://app.compozy.com/auth/callback
//
// src/platform/auth/redirect.ts reads the same variable. Set the variable, not only the option, when an
// Android build uses another link.
const fs = require("node:fs");
const path = require("node:path");
const {
  AndroidConfig,
  createRunOncePlugin,
  withAndroidManifest,
  withAppBuildGradle,
  withDangerousMod,
  withEntitlementsPlist,
  withInfoPlist,
} = require("expo/config-plugins");

const pkg = require("../package.json");
const { alertTexts, withAlertTitles } = require("./alertText");
const withNotificationService = require("./withNotificationService");

const AAR_MARKER = "// compozy-bridge: mobilebridge.aar";
/** `AlertText.kt` reads this asset. */
const ALERT_ASSET = "compozy_alert_text.json";

function resolveOptions(options = {}) {
  const cloudOrigin = (
    options.cloudOrigin ||
    process.env.EXPO_PUBLIC_COMPOZY_CLOUD_URL ||
    "https://cloud.compozy.com"
  ).replace(/\/+$/, "");
  const redirectURI =
    options.redirectURI ||
    process.env.EXPO_PUBLIC_COMPOZY_AUTH_REDIRECT_URI ||
    "https://app.compozy.com/auth/callback";
  const link = URL.canParse(redirectURI) ? new URL(redirectURI) : null;
  if (link?.protocol !== "https:") {
    throw new Error(
      `compozy-bridge: the sign-in redirect must be an https app link: ${redirectURI}`
    );
  }
  return { cloudOrigin, redirectURI, appLinkHost: link.hostname, callbackPath: link.pathname };
}

function addUnique(list, value) {
  const out = Array.isArray(list) ? [...list] : [];
  if (!out.includes(value)) out.push(value);
  return out;
}

function withIos(config, options, texts) {
  const bundleId = config.ios?.bundleIdentifier || "com.compozy.app";
  const sharedGroup = `$(AppIdentifierPrefix)${bundleId}.shared`;
  config = withAlertTitles(config, texts);
  config = withNotificationService(config, {
    appBundleId: bundleId,
    accessGroup: sharedGroup,
    texts,
  });
  config = withInfoPlist(config, mod => {
    mod.modResults.CompozyCloudOrigin = options.cloudOrigin;
    mod.modResults.CompozyAuthRedirectURI = options.redirectURI;
    mod.modResults.CompozyKeychainAccessGroup = sharedGroup;
    return mod;
  });
  return withEntitlementsPlist(config, mod => {
    const entitlements = mod.modResults;
    entitlements["com.apple.developer.applesignin"] = ["Default"];
    let domains = entitlements["com.apple.developer.associated-domains"];
    for (const service of ["webcredentials", "applinks"]) {
      domains = addUnique(domains, `${service}:${options.appLinkHost}`);
    }
    entitlements["com.apple.developer.associated-domains"] = domains;
    // The first group is the default for items without an explicit group (tokens, signing key).
    let groups = addUnique(
      entitlements["keychain-access-groups"],
      `$(AppIdentifierPrefix)${bundleId}`
    );
    groups = addUnique(groups, sharedGroup);
    entitlements["keychain-access-groups"] = groups;
    return mod;
  });
}

function withAndroid(config, options, texts) {
  config = withDangerousMod(config, [
    "android",
    mod => {
      const assets = path.join(mod.modRequest.platformProjectRoot, "app/src/main/assets");
      fs.mkdirSync(assets, { recursive: true });
      fs.writeFileSync(path.join(assets, ALERT_ASSET), JSON.stringify(texts));
      return mod;
    },
  ]);
  config = withAndroidManifest(config, mod => {
    const manifest = mod.modResults;
    const app = AndroidConfig.Manifest.getMainApplicationOrThrow(manifest);
    app.$["android:allowBackup"] = "false";
    AndroidConfig.Manifest.addMetaDataItemToMainApplication(
      app,
      "com.compozy.bridge.CLOUD_ORIGIN",
      options.cloudOrigin
    );
    AndroidConfig.Manifest.addMetaDataItemToMainApplication(
      app,
      "com.compozy.bridge.AUTH_REDIRECT_URI",
      options.redirectURI
    );
    const activity = AndroidConfig.Manifest.getMainActivityOrThrow(manifest);
    const filters = activity["intent-filter"] || [];
    const exists = filters.some(filter =>
      (filter.data || []).some(
        data =>
          data.$["android:host"] === options.appLinkHost &&
          data.$["android:path"] === options.callbackPath
      )
    );
    if (!exists) {
      filters.push({
        $: { "android:autoVerify": "true" },
        action: [{ $: { "android:name": "android.intent.action.VIEW" } }],
        category: [
          { $: { "android:name": "android.intent.category.DEFAULT" } },
          { $: { "android:name": "android.intent.category.BROWSABLE" } },
        ],
        data: [
          {
            $: {
              "android:scheme": "https",
              "android:host": options.appLinkHost,
              "android:path": options.callbackPath,
            },
          },
        ],
      });
    }
    activity["intent-filter"] = filters;
    return mod;
  });
  return withAppBuildGradle(config, mod => {
    if (mod.modResults.contents.includes(AAR_MARKER)) return mod;
    const appDir = path.join(mod.modRequest.platformProjectRoot, "app");
    const aar = path.relative(
      appDir,
      path.join(__dirname, "..", "android", "libs", "mobilebridge.aar")
    );
    const line = `    implementation files("${aar.split(path.sep).join("/")}") ${AAR_MARKER}`;
    const contents = mod.modResults.contents.replace(
      /^dependencies\s*\{/m,
      match => `${match}\n${line}`
    );
    if (!contents.includes(AAR_MARKER)) {
      throw new Error(
        "compozy-bridge: android/app/build.gradle has no dependencies block to link mobilebridge.aar."
      );
    }
    mod.modResults.contents = contents;
    return mod;
  });
}

function withCompozyBridge(config, rawOptions) {
  const options = resolveOptions(rawOptions);
  const texts = alertTexts();
  config = withIos(config, options, texts);
  config = withAndroid(config, options, texts);
  return config;
}

module.exports = createRunOncePlugin(withCompozyBridge, pkg.name, pkg.version);
module.exports.resolveOptions = resolveOptions;
