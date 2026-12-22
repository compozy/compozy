// The React Native preset makes the state a function. The app reads it as a string.
require("react-native").AppState.currentState = "active";

// Uniwind compiles className and the theme at build time through Metro. Jest has no
// Metro, so classes are inert and every token has one value: assert behavior and
// text, never styles.
jest.mock("uniwind", () => ({
  useCSSVariable: () => "#808080",
  useUniwind: () => ({ theme: "light", hasAdaptiveThemes: true }),
  ScopedTheme: ({ children }) => children,
  Uniwind: { setTheme: jest.fn() },
}));

jest.mock(
  "react-native-safe-area-context",
  () => jest.requireActual("react-native-safe-area-context/jest/mock").default
);

jest.mock("expo-local-authentication", () => ({
  SecurityLevel: { NONE: 0, SECRET: 1, BIOMETRIC_WEAK: 2, BIOMETRIC_STRONG: 3 },
  authenticateAsync: jest.fn(),
  hasHardwareAsync: jest.fn(async () => true),
  isEnrolledAsync: jest.fn(async () => true),
  getEnrolledLevelAsync: jest.fn(async () => 3),
}));

// Jest has no native code. Tests pass their own bridge functions to the platform services.
jest.mock("compozy-bridge/src/CompozyBridgeModule", () => ({ __esModule: true, default: {} }));

jest.mock("expo-haptics", () => ({
  NotificationFeedbackType: { Success: "success", Warning: "warning", Error: "error" },
  selectionAsync: jest.fn(async () => undefined),
  notificationAsync: jest.fn(async () => undefined),
}));

jest.mock("expo-clipboard", () => ({ setStringAsync: jest.fn(async () => true) }));

// Skia draws on the GPU. Its art is decorative, so a test renders none of it.
jest.mock("@shopify/react-native-skia", () => ({
  Canvas: () => null,
  Fill: () => null,
  Shader: () => null,
  Skia: { RuntimeEffect: { Make: () => null } },
}));
