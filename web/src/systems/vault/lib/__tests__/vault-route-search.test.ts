// Suite: Vault route validation
// Invariant: a direct Vault selection survives route normalization as an exact, trimmed ref,
// and only namespaces and tabs that Vault has survive.
// Boundary IN: TanStack Router search values.
// Boundary OUT: Vault page selection and API transport.
import { describe, expect, it } from "vitest";

import { validateVaultSearch } from "../vault-route-search";

describe("validateVaultSearch", () => {
  it("Should preserve a trimmed direct-selection ref alongside list controls", () => {
    expect(
      validateVaultSearch({
        namespace: "providers",
        q: "vault:providers/",
        ref: "  vault:providers/openai  ",
        view: "cards",
      })
    ).toEqual({
      namespace: "providers",
      q: "vault:providers/",
      ref: "vault:providers/openai",
      view: "cards",
    });
  });

  it("Should keep the 1Password tab and drop an unknown one", () => {
    expect(validateVaultSearch({ tab: "1password" }).tab).toBe("1password");
    expect(validateVaultSearch({ tab: "secrets" }).tab).toBeUndefined();
    expect(validateVaultSearch({ tab: "history" }).tab).toBeUndefined();
  });

  it("Should drop a blank direct-selection ref", () => {
    expect(validateVaultSearch({ ref: "   " })).toEqual({
      namespace: undefined,
      q: undefined,
      ref: undefined,
      view: undefined,
    });
  });

  it.each(["profiles", "observability", "browser"])(
    "Should keep the %s namespace filter",
    namespace => {
      expect(validateVaultSearch({ namespace, q: `vault:${namespace}/` })).toEqual({
        namespace,
        q: `vault:${namespace}/`,
        ref: undefined,
        view: undefined,
      });
    }
  );

  it("Should drop an unknown namespace filter", () => {
    expect(validateVaultSearch({ namespace: "secrets" })).toEqual({
      namespace: undefined,
      q: undefined,
      ref: undefined,
      view: undefined,
    });
  });
});
