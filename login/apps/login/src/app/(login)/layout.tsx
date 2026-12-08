import "@/styles/globals.scss";
import "@fontsource-variable/geist";

import { LanguageProvider } from "@/components/language-provider";
import { LanguageSwitcher } from "@/components/language-switcher";
import { RuaLensBrandPanel } from "@/components/rualens-brand-panel";
import { RuaLensShell } from "@/components/rualens-shell";
import { Skeleton } from "@/components/skeleton";
import { ThemeProvider } from "@/components/theme-provider";
import ThemeSwitch from "@/components/theme-switch";
import { LANGS, getLanguage } from "@/lib/i18n";
import { getServiceConfig } from "@/lib/service-url";
import { getAllowedLanguages } from "@/lib/zitadel";
import * as Tooltip from "@radix-ui/react-tooltip";
import type { Metadata } from "next";
import { getLocale, getTranslations } from "next-intl/server";
import { headers } from "next/headers";
import React, { Suspense } from "react";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("common");
  const base = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
  return {
    // Every page title ends with the product name, like the tabs of the app.
    title: { default: t("title"), template: "%s · RuaLens" },
    icons: {
      icon: [
        { url: `${base}/favicon/favicon.svg`, type: "image/svg+xml" },
        { url: `${base}/favicon/favicon.ico`, sizes: "32x32" },
      ],
      apple: `${base}/favicon/apple-touch-icon.png`,
    },
  };
}

export default async function RootLayout({ children }: { children: React.ReactNode }) {
  const _headers = await headers();
  const { serviceConfig } = getServiceConfig(_headers);

  let languages = LANGS;
  try {
    const settings = await getAllowedLanguages({ serviceConfig });
    if (settings.allowedLanguages?.length) {
      languages = settings.allowedLanguages
        .filter((code) => LANGS.find((l) => l.code === code))
        .map((code) => getLanguage(code));
    }
  } catch (e) {
    console.error("Failed to load supported languages", e);
  }

  const locale = await getLocale().catch(() => "en");

  return (
    <html lang={locale} suppressHydrationWarning>
      <head />
      <body>
        <ThemeProvider>
          <Tooltip.Provider>
            <Suspense
              fallback={
                <RuaLensShell>
                  <Skeleton>
                    <div className="h-40"></div>
                  </Skeleton>
                </RuaLensShell>
              }
            >
              <LanguageProvider>
                <RuaLensShell
                  aside={<RuaLensBrandPanel />}
                  footer={
                    <>
                      <LanguageSwitcher languages={languages} />
                      <ThemeSwitch />
                    </>
                  }
                >
                  {children}
                </RuaLensShell>
              </LanguageProvider>
            </Suspense>
          </Tooltip.Provider>
        </ThemeProvider>
      </body>
    </html>
  );
}
