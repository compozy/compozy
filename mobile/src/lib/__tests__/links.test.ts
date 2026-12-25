import { waitFor } from "@testing-library/react-native";
import * as WebBrowser from "expo-web-browser";
import { Alert, Linking } from "react-native";

import { openLink } from "../links";

jest.mock("expo-web-browser", () => ({ openBrowserAsync: jest.fn() }));

const openBrowser = jest.mocked(WebBrowser.openBrowserAsync);

describe("openLink", () => {
  let openURL: jest.SpyInstance;

  beforeEach(() => {
    // The sheet refuses the URL, so the link goes to the system.
    openBrowser.mockReset().mockRejectedValue(new Error("refused"));
    openURL = jest.spyOn(Linking, "openURL").mockResolvedValue(undefined);
  });

  afterEach(() => openURL.mockRestore());

  test.each(["https://github.com/compozy/compozy/pull/1", "HTTP://example.com"])(
    "%s falls back to the system browser",
    async url => {
      openLink(url);
      expect(openBrowser).toHaveBeenCalledWith(url);
      await waitFor(() => expect(openURL).toHaveBeenCalledWith(url));
    }
  );

  test("an email address opens the mail app, and shows itself without one", async () => {
    const alert = jest.spyOn(Alert, "alert").mockImplementation(() => undefined);
    openLink("mailto:ana@example.com?subject=Hi");
    expect(openURL).toHaveBeenCalledWith("mailto:ana@example.com?subject=Hi");
    expect(openBrowser).not.toHaveBeenCalled();
    expect(alert).not.toHaveBeenCalled();

    openURL.mockRejectedValue(new Error("no mail app"));
    openLink("mailto:ana@example.com?subject=Hi");
    await waitFor(() => expect(alert).toHaveBeenCalledWith("Write to ana@example.com."));
    alert.mockRestore();
  });

  test.each(["tel:123", "compozy://session", "file:///tmp/a", "example.com", ""])(
    '"%s" opens nothing',
    url => {
      openLink(url);
      expect(openBrowser).not.toHaveBeenCalled();
      expect(openURL).not.toHaveBeenCalled();
    }
  );
});
