import { createStoreLogic } from "@xstate/store";

/** Each result group keeps its own expansion state while the component is mounted. */
export const sessionSearchGroupLogic = createStoreLogic({
  context: { collapsed: false },
  on: {
    toggled: ({ collapsed }) => ({ collapsed: !collapsed }),
  },
});
