import { defineProtoConfig } from "@protohq/cli/config";

export default defineProtoConfig({
  title: "Compozy mobile",
  expo: {
    replace: {
      "@/data/app-data-source": "./proto/app-data-source.ts",
    },
  },
});
