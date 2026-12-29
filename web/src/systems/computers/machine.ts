// Narrow public entry for how a computer looks and reads.
//
// The map loads only these parts. The full barrel (`@/systems/computers`) also loads settings
// and session code, which the map and its Node tests do not need.

export { ComputerIcon, type ComputerIconProps } from "./components/computer-icon";
export { computerPlatformSign } from "./lib/computer-platform-sign";
export { modelLine } from "./lib/model-line";
