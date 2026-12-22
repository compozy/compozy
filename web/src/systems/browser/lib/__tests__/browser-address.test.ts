import { describe, expect, it } from "vitest";
import { browserAddress, parseAddress, searchEngineName } from "../browser-address";

describe("Browser address", () => {
  it.each([
    ["mybox:3000", "http://mybox:3000/"],
    ["localhost", "http://localhost/"],
    ["localhost/a b", "http://localhost/a%20b"],
    ["shop.localhost:5173/cart", "http://shop.localhost:5173/cart"],
    ["printer.local", "http://printer.local/"],
    ["127.0.0.1:8080", "http://127.0.0.1:8080/"],
    ["10.0.0.5:8080", "http://10.0.0.5:8080/"],
    ["172.16.4.1", "http://172.16.4.1/"],
    ["172.32.4.1", "https://172.32.4.1/"],
    ["192.168.0.10", "http://192.168.0.10/"],
    ["169.254.1.2", "http://169.254.1.2/"],
    ["[::1]:5173", "http://[::1]:5173/"],
    ["[fe80::1]", "http://[fe80::1]/"],
    ["example.com:8080", "http://example.com:8080/"],
    ["example.com:443", "https://example.com/"],
    ["8.8.8.8", "https://8.8.8.8/"],
    ["example.com", "https://example.com/"],
    ["münchen.de", "https://xn--mnchen-3ya.de/"],
    ["node.js/api", "https://node.js/api"],
    ["example.com/a b?q=1", "https://example.com/a%20b?q=1"],
    ["http://example.com/receipt", "http://example.com/receipt"],
    [" https://example.com ", "https://example.com/"],
  ])("opens %s", (input, href) => {
    expect(parseAddress(input)).toEqual({ kind: "address", href });
  });

  it.each([
    "node.js",
    "main.go",
    "mybox",
    "red shoes",
    "and/or what",
    "how? why",
    "c#",
    "3.14",
    "16:9",
    "24/7",
    "std::vector",
    "lodash@4.17",
    "@protohq/cli",
    "site:example.com",
    "192.168.0.300",
  ])("searches for %s", input => {
    expect(parseAddress(input)).toEqual({ kind: "search", text: input });
  });

  it("opens a bare name that has a known visit", () => {
    expect(parseAddress("node.js", host => host === "node.js")).toEqual({
      kind: "address",
      href: "https://node.js/",
    });
  });

  it.each([
    ["http://local host:5173", "space"],
    ["javascript:alert(1)", "scheme"],
    ["file:///etc/hosts", "scheme"],
    ["https://ana:secret@example.com", "credentials"],
    ["ana:secret@example.com", "credentials"],
    ["mybox:99999", "port"],
    ["http://", "host"],
  ])("rejects %s because of its %s", (input, problem) => {
    expect(parseAddress(input)).toEqual({ kind: "invalid", problem });
    expect(browserAddress(input)).toBeNull();
  });

  it("sends search text to the selected engine only", () => {
    expect(parseAddress("  ")).toEqual({ kind: "empty" });
    expect(browserAddress("red shoes", "https://search.example/?q=%s")).toBe(
      "https://search.example/?q=red%20shoes"
    );
    expect(browserAddress("red shoes", "javascript:%s")).toBeNull();
    expect(searchEngineName()).toBe("DuckDuckGo");
    expect(searchEngineName("https://search.example/?q=%s")).toBe("search.example");
  });
});
