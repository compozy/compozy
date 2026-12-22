// Metro for the CompozyOS mobile app. Expo resolves the bun workspace on its own.
// Uniwind compiles global.css (and the generated token theme) at build time.
// The gallery is a separate entry point: with STORYBOOK_ENABLED=true, withStorybook
// replaces index.ts with .rnstorybook/index.tsx. Otherwise it changes nothing, and
// Storybook never enters an app bundle.
const { getDefaultConfig } = require("expo/metro-config");
const { withStorybook } = require("@storybook/react-native/withStorybook");
const { withUniwindConfig } = require("uniwind/metro");

const config = getDefaultConfig(__dirname);

const uniwindConfig = withUniwindConfig(config, {
  cssEntryFile: "./global.css",
  dtsFile: "./uniwind-types.d.ts",
});

module.exports = withStorybook(uniwindConfig, {
  enabled: process.env.STORYBOOK_ENABLED === "true",
  configPath: "./.rnstorybook",
});
