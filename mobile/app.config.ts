import type { ConfigContext, ExpoConfig } from "expo/config";

import en from "./locales/en.json";
import ptBR from "./locales/pt-BR.json";

type AppVariant = "development" | "preview" | "production";

// Operator-provisioned values. Builds without them still run in Expo Go and in
// local dev clients; EAS builds need COMPOZY_EAS_PROJECT_ID.
const env = {
  variant: (process.env.APP_VARIANT ?? "development") as AppVariant,
  easProjectId: process.env.COMPOZY_EAS_PROJECT_ID?.trim() || undefined,
  appleTeamId: process.env.COMPOZY_APPLE_TEAM_ID?.trim() || undefined,
  // The path of google-services.json. EAS writes the file from a file variable. A build without it
  // runs, but Android gets no notification.
  googleServicesFile: process.env.GOOGLE_SERVICES_JSON?.trim() || undefined,
};

const BUNDLE_ID = "com.compozy.app";
// The store privacy page repeats these texts (store/privacy/app-store-privacy-labels.md).
const FACE_ID_REASON = en.ios.NSFaceIDUsageDescription;
const CAMERA_REASON = en.ios.NSCameraUsageDescription;

const VARIANTS: Record<AppVariant, { name: string; suffix: string; scheme: string }> = {
  development: { name: "CompozyOS Dev", suffix: ".dev", scheme: "compozy-dev" },
  preview: { name: "CompozyOS Preview", suffix: ".preview", scheme: "compozy-preview" },
  production: { name: "CompozyOS", suffix: "", scheme: "compozy" },
};

// Static faces, one family per typeface (`src/theme/fonts.ts` loads the same files in Expo Go).
// Relative paths keep the build fingerprint equal on every machine.
const FIGTREE = "./node_modules/@expo-google-fonts/figtree";
const GEIST_MONO = "./node_modules/@expo-google-fonts/geist-mono";
const FONTS = [
  {
    fontFamily: "Figtree",
    fontDefinitions: [
      { path: `${FIGTREE}/400Regular/Figtree_400Regular.ttf`, weight: 400 },
      { path: `${FIGTREE}/500Medium/Figtree_500Medium.ttf`, weight: 500 },
      { path: `${FIGTREE}/600SemiBold/Figtree_600SemiBold.ttf`, weight: 600 },
    ],
  },
  {
    fontFamily: "Geist Mono",
    fontDefinitions: [
      { path: `${GEIST_MONO}/400Regular/GeistMono_400Regular.ttf`, weight: 400 },
      { path: `${GEIST_MONO}/500Medium/GeistMono_500Medium.ttf`, weight: 500 },
    ],
  },
];

// The data that the app and its SDKs collect. Each type is linked to the user and never used for
// tracking. The store answers must be equal (store/privacy/app-store-privacy-labels.md).
const COLLECTED_DATA = [
  "EmailAddress",
  "Name",
  "UserID",
  "DeviceID",
  "CoarseLocation",
  "OtherDataTypes",
  "PurchaseHistory",
];

// CocoaPods adds the reasons of each package that has its own manifest. These reasons cover the code
// without one. The store privacy page names that code.
const REQUIRED_REASONS = [
  { api: "UserDefaults", reason: "CA92.1" },
  { api: "FileTimestamp", reason: "C617.1" },
  { api: "SystemBootTime", reason: "35F9.1" },
];

export default ({ config }: ConfigContext): ExpoConfig => {
  const variant = VARIANTS[env.variant] ?? VARIANTS.development;
  const bundleId = `${BUNDLE_ID}${variant.suffix}`;
  return {
    ...config,
    name: variant.name,
    slug: "compozy",
    owner: "compozy",
    version: "1.0.0",
    scheme: variant.scheme,
    orientation: "portrait",
    userInterfaceStyle: "automatic",
    // The system shows its permission prompts in its own language, not in the choice of the app.
    // The texts are objects, not paths, so a change of a text changes the build fingerprint. The
    // keys are the languages of `packages/i18n`: the bridge plugin adds the notification titles.
    locales: { en, "pt-BR": ptBR },
    icon: "./assets/icon.png",
    runtimeVersion: { policy: "fingerprint" },
    // The app runs only the JavaScript of its build, and sends no request to an update server. An
    // update would need a signature of our own first.
    updates: { enabled: false },
    ios: {
      bundleIdentifier: bundleId,
      appleTeamId: env.appleTeamId,
      // Tablet layouts are out of scope for v1. iPad runs the phone app in compatibility mode.
      supportsTablet: false,
      deploymentTarget: "17.4",
      usesAppleSignIn: true,
      privacyManifests: {
        NSPrivacyTracking: false,
        NSPrivacyTrackingDomains: [],
        NSPrivacyCollectedDataTypes: COLLECTED_DATA.map(type => ({
          NSPrivacyCollectedDataType: `NSPrivacyCollectedDataType${type}`,
          NSPrivacyCollectedDataTypeLinked: true,
          NSPrivacyCollectedDataTypeTracking: false,
          NSPrivacyCollectedDataTypePurposes: ["NSPrivacyCollectedDataTypePurposeAppFunctionality"],
        })),
        NSPrivacyAccessedAPITypes: REQUIRED_REASONS.map(({ api, reason }) => ({
          NSPrivacyAccessedAPIType: `NSPrivacyAccessedAPICategory${api}`,
          NSPrivacyAccessedAPITypeReasons: [reason],
        })),
      },
      infoPlist: {
        // The operator confirms the export-compliance answer before the first store upload.
        ITSAppUsesNonExemptEncryption: false,
        // Lets the system read the languages of `locales`.
        CFBundleAllowMixedLocalizations: true,
        NSFaceIDUsageDescription: FACE_ID_REASON,
        NSCameraUsageDescription: CAMERA_REASON,
      },
    },
    android: {
      package: bundleId,
      googleServicesFile: env.googleServicesFile,
      adaptiveIcon: {
        foregroundImage: "./assets/adaptive-icon.png",
        backgroundColor: "#0a0a0a",
      },
    },
    plugins: [
      "expo-router",
      [
        "expo-font",
        {
          android: { fonts: FONTS },
          // iOS reads the family and the weight from the font file.
          ios: { fonts: FONTS.flatMap(font => font.fontDefinitions.map(face => face.path)) },
        },
      ],
      // Owns the sign-in link (associated domains, App Link), the Keychain groups, and the Go bridge.
      "./modules/compozy-bridge/app.plugin.js",
      [
        "expo-notifications",
        {
          // A development build gets APNs sandbox tokens. Every other profile uses production.
          mode: env.variant === "development" ? "development" : "production",
          // Removes a notification that another device answered.
          enableBackgroundRemoteNotifications: true,
        },
      ],
      ["expo-local-authentication", { faceIDPermission: FACE_ID_REASON }],
      [
        "expo-image-picker",
        // The system photo picker needs no photo library permission, and the app records no video.
        { cameraPermission: CAMERA_REASON, photosPermission: false, microphonePermission: false },
      ],
      ["expo-build-properties", { android: { minSdkVersion: 26 } }],
      [
        "expo-splash-screen",
        {
          image: "./assets/mark.png",
          // The first frame of the welcome screen is equal: the symbol at 132 pt on black, in both
          // themes (`src/features/auth/welcome/`).
          imageWidth: 132,
          resizeMode: "contain",
          backgroundColor: "#000000",
          dark: { image: "./assets/mark.png", backgroundColor: "#000000" },
        },
      ],
    ],
    experiments: { typedRoutes: true },
    extra: {
      appVariant: env.variant,
      eas: env.easProjectId ? { projectId: env.easProjectId } : undefined,
    },
  };
};
