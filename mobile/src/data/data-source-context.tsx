import { createContext, use, type ReactNode } from "react";

import type { CompozyDataSource } from "./data-source";

const DataSourceContext = createContext<CompozyDataSource | null>(null);

export function DataSourceProvider({
  value,
  children,
}: {
  value: CompozyDataSource;
  children: ReactNode;
}) {
  return <DataSourceContext value={value}>{children}</DataSourceContext>;
}

/** The data source of the running app (`app-data-source.ts` selects it). */
export function useDataSource(): CompozyDataSource {
  const value = use(DataSourceContext);
  if (!value) throw new Error("useDataSource needs a DataSourceProvider above it.");
  return value;
}

/** For a part that also draws without data, as in a gallery story: null outside a provider. */
export function useOptionalDataSource(): CompozyDataSource | null {
  return use(DataSourceContext);
}
