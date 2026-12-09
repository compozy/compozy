import { createFileRoute, redirect } from "@tanstack/react-router";

export const Route = createFileRoute("/_app/tasks/$")({
  validateSearch: (search: Record<string, unknown>) => search,
  beforeLoad: () => {
    throw redirect({ to: "/sessions", replace: true });
  },
});
