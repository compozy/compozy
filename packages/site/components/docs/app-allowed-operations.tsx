import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/docs_ui";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
  TableCaption,
} from "@compozy/ui";
import manifest from "../../../../openapi/sdk-samples.json";
import { appAllowedOperations, type SDKSampleManifest } from "@/lib/sdk-samples";

export function AppAllowedOperations({
  locale = "en",
  samples = manifest as SDKSampleManifest,
}: {
  locale?: Locale;
  samples?: SDKSampleManifest;
}) {
  return (
    <>
      <p>{m.docs_ui_permitted({}, { locale })}</p>
      {appAllowedOperations(samples).map(([resource, operations]) => (
        <Table key={resource}>
          <TableCaption>{resource}</TableCaption>
          <TableHeader>
            <TableRow>
              <TableHead>{m.docs_ui_op({}, { locale })}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {operations.map(operation => (
              <TableRow key={operation}>
                <TableCell>
                  <code>{operation}</code>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      ))}
    </>
  );
}
