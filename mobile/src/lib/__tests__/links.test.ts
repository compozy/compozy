import { waitFor } from "@testing-library/react-native";
import * as WebBrowser from "expo-web-browser";
import { Linking } from "react-native";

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

  test.each(["tel:123", "compozy://session", "file:///tmp/a", "example.com", ""])(
    '"%s" opens nothing',
    url => {
      openLink(url);
      expect(openBrowser).not.toHaveBeenCalled();
      expect(openURL).not.toHaveBeenCalled();
    }
  );
});
