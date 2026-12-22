// Keep this import first: it sets up polyfills that the other Storybook packages need.
import { view } from "./storybook.requires";
import AsyncStorage from "@react-native-async-storage/async-storage";
import { registerRootComponent } from "expo";

const StorybookUI = view.getStorybookUI({
  storage: {
    getItem: AsyncStorage.getItem,
    setItem: AsyncStorage.setItem,
  },
});

// With STORYBOOK_ENABLED=true, Metro serves this file in place of index.ts (metro.config.js).
registerRootComponent(StorybookUI);

export default StorybookUI;
