// Adds the Notification Service Extension to the iOS project. The extension opens the encrypted text
// of a notification before iOS shows it (notification-service/). It reads one Keychain access group,
// the group of the push key and the language of the app, and it has no other entitlement.
const fs = require("node:fs");
const path = require("node:path");
const { withDangerousMod, withXcodeProject } = require("expo/config-plugins");

const TARGET = "CompozyNotifications";
const SOURCES = ["NotificationService.swift", "AlertText.swift", "PushEnvelope.swift"];
const SOURCE_DIR = path.join(__dirname, "..", "notification-service");
const INFO_PLIST = `${TARGET}-Info.plist`;
const ENTITLEMENTS = `${TARGET}.entitlements`;

function plist(body) {
  return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
${body}
</dict>
</plist>
`;
}

function escapeXml(text) {
  return text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
}

/** A nested dictionary of strings. */
function dict(value) {
  if (typeof value === "string") return `<string>${escapeXml(value)}</string>`;
  const entries = Object.entries(value).map(([key, item]) => `<key>${key}</key>${dict(item)}`);
  return `<dict>${entries.join("")}</dict>`;
}

function infoPlist(accessGroup, texts) {
  return plist(`  <key>CFBundleDevelopmentRegion</key>
  <string>$(DEVELOPMENT_LANGUAGE)</string>
  <key>CFBundleDisplayName</key>
  <string>${TARGET}</string>
  <key>CFBundleExecutable</key>
  <string>$(EXECUTABLE_NAME)</string>
  <key>CFBundleIdentifier</key>
  <string>$(PRODUCT_BUNDLE_IDENTIFIER)</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>$(PRODUCT_NAME)</string>
  <key>CFBundlePackageType</key>
  <string>XPC!</string>
  <key>CFBundleShortVersionString</key>
  <string>$(MARKETING_VERSION)</string>
  <key>CFBundleVersion</key>
  <string>$(CURRENT_PROJECT_VERSION)</string>
  <key>CompozyAlertText</key>
  ${dict(texts)}
  <key>CompozyKeychainAccessGroup</key>
  <string>${accessGroup}</string>
  <key>NSExtension</key>
  <dict>
    <key>NSExtensionPointIdentifier</key>
    <string>com.apple.usernotifications.service</string>
    <key>NSExtensionPrincipalClass</key>
    <string>$(PRODUCT_MODULE_NAME).NotificationService</string>
  </dict>`);
}

function entitlements(accessGroup) {
  return plist(`  <key>keychain-access-groups</key>
  <array>
    <string>${accessGroup}</string>
  </array>`);
}

function withFiles(config, { accessGroup, texts }) {
  return withDangerousMod(config, [
    "ios",
    mod => {
      const directory = path.join(mod.modRequest.platformProjectRoot, TARGET);
      fs.mkdirSync(directory, { recursive: true });
      for (const source of SOURCES) {
        fs.copyFileSync(path.join(SOURCE_DIR, source), path.join(directory, source));
      }
      fs.writeFileSync(path.join(directory, INFO_PLIST), infoPlist(accessGroup, texts));
      fs.writeFileSync(path.join(directory, ENTITLEMENTS), entitlements(accessGroup));
      return mod;
    },
  ]);
}

function withTarget(config, { bundleId }) {
  return withXcodeProject(config, mod => {
    const project = mod.modResults;
    // `addTarget` writes the name in quotes. A second prebuild without `--clean` must find it.
    if (project.pbxTargetByName(TARGET) || project.pbxTargetByName(`"${TARGET}"`)) return mod;
    // `addTarget` adds a dependency only when these sections exist.
    const objects = project.hash.project.objects;
    objects.PBXTargetDependency ??= {};
    objects.PBXContainerItemProxy ??= {};

    const group = project.addPbxGroup([...SOURCES, INFO_PLIST, ENTITLEMENTS], TARGET, TARGET);
    const { mainGroup } = project.getFirstProject().firstProject;
    project.addToPbxGroup(group.uuid, mainGroup);

    // The app target gets a copy phase that embeds the extension.
    const target = project.addTarget(TARGET, "app_extension", TARGET, bundleId);
    project.addBuildPhase(SOURCES, "PBXSourcesBuildPhase", "Sources", target.uuid);
    project.addBuildPhase([], "PBXResourcesBuildPhase", "Resources", target.uuid);
    project.addBuildPhase([], "PBXFrameworksBuildPhase", "Frameworks", target.uuid);

    const list = project.pbxXCConfigurationList()[target.pbxNativeTarget.buildConfigurationList];
    const sections = project.pbxXCBuildConfigurationSection();
    for (const { value } of list.buildConfigurations) {
      Object.assign(sections[value].buildSettings, {
        APPLICATION_EXTENSION_API_ONLY: "YES",
        CODE_SIGN_ENTITLEMENTS: `"${TARGET}/${ENTITLEMENTS}"`,
        // The App Store accepts an extension only with the version of its app.
        CURRENT_PROJECT_VERSION: `"${config.ios?.buildNumber ?? "1"}"`,
        MARKETING_VERSION: `"${config.version ?? "1.0.0"}"`,
        IPHONEOS_DEPLOYMENT_TARGET: `"${config.ios?.deploymentTarget ?? "17.4"}"`,
        SWIFT_VERSION: "5.0",
        TARGETED_DEVICE_FAMILY: `"1"`,
        ...(config.ios?.appleTeamId ? { DEVELOPMENT_TEAM: config.ios.appleTeamId } : {}),
      });
    }
    return mod;
  });
}

/** EAS makes the signing profile of the extension from this entry, before the Xcode project exists. */
function withSigning(config, { bundleId, accessGroup }) {
  const eas = config.extra?.eas ?? {};
  const ios = eas.build?.experimental?.ios ?? {};
  const extensions = (ios.appExtensions ?? []).filter(({ targetName }) => targetName !== TARGET);
  extensions.push({
    targetName: TARGET,
    bundleIdentifier: bundleId,
    entitlements: { "keychain-access-groups": [accessGroup] },
  });
  config.extra = {
    ...config.extra,
    eas: {
      ...eas,
      build: {
        ...eas.build,
        experimental: { ...eas.build?.experimental, ios: { ...ios, appExtensions: extensions } },
      },
    },
  };
  return config;
}

/**
 * `accessGroup` is the Keychain group of the push key (`CompozyKeychainAccessGroup`). `texts` holds
 * the words of each language (alertText.js).
 */
module.exports = function withNotificationService(config, { appBundleId, accessGroup, texts }) {
  const props = { bundleId: `${appBundleId}.notifications`, accessGroup, texts };
  return withTarget(withFiles(withSigning(config, props), props), props);
};
