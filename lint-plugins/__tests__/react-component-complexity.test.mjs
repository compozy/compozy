import { describe, expect, it } from "vitest";
import plugin from "../react-component-complexity.mjs";

const rule = plugin.rules["max-component-complexity"];

function reportsFor(hookNames) {
  const reports = [];
  const visitor = rule.create({ options: [], report: report => reports.push(report) });
  const component = { type: "FunctionDeclaration", id: { type: "Identifier", name: "Panel" } };
  visitor.FunctionDeclaration(component);
  for (const name of hookNames) {
    visitor.CallExpression({
      type: "CallExpression",
      callee: { type: "Identifier", name },
      arguments: [],
      parent: component,
    });
  }
  visitor["FunctionDeclaration:exit"](component);
  return reports;
}

describe("React component complexity", () => {
  const fiveBehaviorHooks = ["useState", "useEffect", "useMemo", "useCallback", "useRef"];

  it("Should report a component with more behavior hooks than the limit", () => {
    expect(reportsFor([...fiveBehaviorHooks, "useQuery"])).toHaveLength(1);
  });

  it("Should not count a locale read as behavior", () => {
    expect(reportsFor([...fiveBehaviorHooks, "useLocale"])).toEqual([]);
    expect(reportsFor([...fiveBehaviorHooks, "useSiteLocale"])).toEqual([]);
  });
});
