import { redirectSystemPath } from "@/app/+native-intent";

describe("links that open no screen", () => {
  test.each([
    "https://app.compozy.com/auth/callback?code=x&state=y",
    "compozy://e2e/clock-skew?ms=1",
    "compozy://e2e/push-target",
    "compozy://notification?event_id=evt_1&kind=finished",
  ])("%s keeps the app where it is, and a launch starts at the first screen", path => {
    expect(redirectSystemPath({ path, initial: false })).toBeNull();
    expect(redirectSystemPath({ path, initial: true })).toBe("/");
  });

  test("every other link opens its screen", () => {
    const path = "compozy://sessions/ses_01";
    expect(redirectSystemPath({ path, initial: true })).toBe(path);
  });
});
