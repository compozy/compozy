// App unit tests run with jest-expo (spec: Testing Approach). Tests live in
// __tests__/ directories next to the code they cover.
/** @type {import("jest").Config} */
module.exports = {
  preset: "jest-expo",
  // Worklets have no native part in Jest, so this resolves their JavaScript implementation.
  resolver: "react-native-reanimated/jest/resolver",
  roots: ["<rootDir>/src", "<rootDir>/scripts", "<rootDir>/modules"],
  testMatch: ["**/__tests__/**/*.test.ts?(x)"],
  moduleNameMapper: {
    // A workspace package can have its own React. The hooks need the one of the app, as in Metro.
    "^react$": "<rootDir>/node_modules/react",
    "^react/(.*)$": "<rootDir>/node_modules/react/$1",
    // Babel adds these imports to workspace packages too, and those do not install the runtime.
    "^@babel/runtime/(.*)$": "<rootDir>/node_modules/@babel/runtime/$1",
    "^@/(.*)$": "<rootDir>/src/$1",
    "^compozy-bridge$": "<rootDir>/modules/compozy-bridge/index.ts",
    "^compozy-bridge/(.*)$": "<rootDir>/modules/compozy-bridge/$1",
    // The package maps React Native to .mjs files, which Jest does not transform.
    "^lucide-react-native/icons/(.*)$":
      "<rootDir>/node_modules/lucide-react-native/dist/cjs/icons/$1.js",
    "\\.css$": "<rootDir>/jest/style-mock.js",
  },
  setupFiles: ["<rootDir>/jest/setup.js"],
  transformIgnorePatterns: [
    "node_modules/(?!(?:\\.bun/[^/]+/node_modules/)?((jest-)?react-native|@react-native(-community)?|expo(nent)?|@expo(nent)?/.*|@expo-google-fonts/.*|react-navigation|@react-navigation/.*|standard-navigation|uniwind|marked|blobatar))",
    // Parts of the Babel transform itself, as in the jest-expo preset.
    "/node_modules/react-native-reanimated/plugin/",
    "/node_modules/react-native-worklets/plugin/",
    "/node_modules/@react-native/babel-preset/",
  ],
};
