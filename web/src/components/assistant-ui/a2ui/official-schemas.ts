import { CommonSchemas } from "@a2ui/web_core/v1_0";
import { z } from "zod3";

// Keep the external schema's recursive type bounded while retaining its runtime validation.
export const dynamicString = CommonSchemas.DynamicString as unknown as z.ZodType<
  string | { "@path": string }
>;

export const dynamicBoolean = CommonSchemas.DynamicBoolean as unknown as z.ZodType<
  boolean | { "@path": string }
>;
export const dynamicNumber = CommonSchemas.DynamicNumber as unknown as z.ZodType<
  number | { "@path": string }
>;

export const childList = CommonSchemas.ChildList as unknown as z.ZodType<
  string[] | { componentId: string; path: string }
>;
export const componentId = CommonSchemas.ComponentId as unknown as z.ZodType<string>;

export const eventAction = CommonSchemas.Action as unknown as z.ZodType<{
  event: { name: string; context?: Record<string, unknown> };
}>;
export const dynamicStringList = CommonSchemas.DynamicStringList as unknown as z.ZodType<
  string[] | { "@path": string }
>;
export const dynamicValue = CommonSchemas.DynamicValue as unknown as z.ZodType<unknown>;
