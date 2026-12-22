/** Metro gives the asset number of an image. */
declare module "*.png" {
  import type { ImageRequireSource } from "react-native";

  const source: ImageRequireSource;
  export default source;
}
