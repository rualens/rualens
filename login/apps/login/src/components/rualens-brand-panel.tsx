import { getTranslations } from "next-intl/server";
import { ReportPreview } from "./rualens-report-preview";

/** RuaLensBrandPanel tells what RuaLens does, next to the sign-in form on wide screens. */
export async function RuaLensBrandPanel() {
  const t = await getTranslations("rualens");
  return (
    <aside className="bg-surface-2 relative flex w-full flex-col overflow-hidden rounded-[22px] px-12 pt-14">
      <div className="max-w-[420px]">
        <p className="text-ink text-[30px] leading-[1.15] font-semibold tracking-[-0.025em]">{t("headline")}</p>
        <p className="text-ink-2 mt-4 text-[15px] leading-relaxed">{t("tagline")}</p>
      </div>
      <ReportPreview />
    </aside>
  );
}
