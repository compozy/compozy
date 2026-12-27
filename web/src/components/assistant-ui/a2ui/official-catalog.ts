import { Catalog } from "@a2ui/web_core";
import { a2uiCatalog } from "@/generated/a2ui-catalog";
import { officialButton } from "./official-button";
import { officialChoicePicker } from "./official-choice-picker";
import { officialChart, officialTable } from "./official-data";
import { officialCheckBox, officialSlider } from "./official-inputs";
import {
  officialCard,
  officialColumn,
  officialDivider,
  officialList,
  officialRow,
} from "./official-layout";
import { officialPill, officialProgressBar } from "./official-status";
import { officialText } from "./official-text";
import { officialTextField } from "./official-text-field";

export const officialCatalog = new Catalog(
  a2uiCatalog.catalogId,
  a2uiCatalog.protocolVersion,
  [
    officialText,
    officialRow,
    officialColumn,
    officialList,
    officialCard,
    officialDivider,
    officialPill,
    officialButton,
    officialTextField,
    officialCheckBox,
    officialChoicePicker,
    officialSlider,
    officialTable,
    officialChart,
    officialProgressBar,
  ],
  []
);
