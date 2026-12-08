"use client";

import { BrandingSettings } from "@zitadel/proto/zitadel/settings/v2/branding_settings_pb";
import React, { Children, ReactNode } from "react";
import { ThemeWrapper } from "./theme-wrapper";

/**
 * DynamicTheme lays out the content of a page inside the RuaLens frame (RuaLensShell): the first child, the title
 * and description, centred above the second, the form. A single child fills the column.
 */
export function DynamicTheme({
  branding,
  children,
}: {
  children: ReactNode | ((isSideBySide: boolean) => ReactNode);
  branding?: BrandingSettings;
}) {
  // The pages that take a function render their single-column variant.
  const actualChildren: ReactNode = React.useMemo(
    () => (typeof children === "function" ? (children as (isSideBySide: boolean) => ReactNode)(false) : children),
    [children],
  );
  const childArray = Children.toArray(actualChildren);

  return (
    <ThemeWrapper branding={branding}>
      {childArray.length > 1 ? (
        <div className="flex w-full flex-col gap-8">
          <div className="flex w-full flex-col items-center text-center">{childArray[0]}</div>
          <div className="w-full">{childArray.slice(1)}</div>
        </div>
      ) : (
        <div className="w-full">{actualChildren}</div>
      )}
    </ThemeWrapper>
  );
}
