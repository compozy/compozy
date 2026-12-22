import { Image } from "react-native";

import chart from "./fixture-assets/error-rate-chart.png";

/** The picture of `fixtureAttachment`, and a stand-in for a photo in the gallery. */
export const fixtureImageUri = Image.resolveAssetSource(chart)?.uri ?? "";
