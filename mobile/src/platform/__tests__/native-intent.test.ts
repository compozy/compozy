import { redirectSystemPath } from "@/app/+native-intent";

describe("links from outside the app", () => {
  test.each([
    // The platform services read these links.
    "https://app.compozy.com/auth/callback?code=x&state=y",
    "compozy://notification?event_id=evt_1&kind=finished",
    "compozy://e2e/clock-skew?ms=1",
    "compozy://e2e/push-target",
    "compozy-dev://expo-development-client/?url=http%3A%2F%2F10.0.0.5%3A8081",
    // Nothing reads these links.
    "compozy://session?computer=c&workspace=w&session=s&title=Other",
    "compozy:///needs-you/request?computer=c&workspace=w&session=s&request=r",
    "compozy://sessions",
    "https://app.compozy.com/auth/other",
    "/session?title=Other",
    "not a link",
  ])("%s keeps the app where it is, and a launch starts at the first screen", path => {
    expect(redirectSystemPath({ path, initial: false })).toBeNull();
    expect(redirectSystemPath({ path, initial: true })).toBe("/");
  });
});
