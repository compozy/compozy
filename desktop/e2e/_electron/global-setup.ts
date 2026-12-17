import { resetGoFixtureCache } from "./go-fixtures";

export default async function globalSetup(): Promise<void> {
  await resetGoFixtureCache();
}
