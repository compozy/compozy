import { describe, expect, it } from "vitest";

import { actions, badge, block, card, link } from "../transcript/index.js";

describe("transcript builders", () => {
  it("serializes an issue card in the exact v1 shape [UT-035]", () => {
    const value = block(
      card({ title: "Issue" }, [
        badge("Done", { tone: "success" }),
        actions([link("o", "Open", "https://a")]),
      ])
    );
    expect(JSON.parse(JSON.stringify(value))).toEqual({
      block: "v1",
      root: {
        type: "card",
        props: { title: "Issue" },
        children: [
          { type: "badge", props: { label: "Done", tone: "success" } },
          {
            type: "actions",
            props: { items: [{ id: "o", title: "Open", kind: "url", url: "https://a" }] },
          },
        ],
      },
    });
  });
});
