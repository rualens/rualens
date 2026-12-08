import { ReactNode } from "react";
import { RuaLensLogo } from "./rualens-logo";

/**
 * RuaLensShell frames every page: a large panel on the grey canvas, with the page on the left under the logo and,
 * on wide screens, the brand panel on the right.
 */
export function RuaLensShell({ children, aside, footer }: { children: ReactNode; aside?: ReactNode; footer?: ReactNode }) {
  return (
    <div className="flex min-h-dvh items-center justify-center p-2 sm:p-6 lg:p-10">
      <div className="rounded-card bg-surface flex min-h-[calc(100dvh-16px)] w-full max-w-[1120px] overflow-hidden sm:min-h-0 lg:min-h-[680px]">
        <div className="flex w-full min-w-0 flex-col px-5 py-6 sm:px-10 sm:py-8 lg:w-1/2 lg:px-14 lg:py-10">
          <RuaLensLogo />
          <main className="mx-auto flex w-full max-w-[380px] flex-1 flex-col justify-center py-10 sm:py-14">{children}</main>
          {footer && <div className="flex flex-wrap items-center justify-between gap-3">{footer}</div>}
        </div>
        {aside && <div className="hidden p-2 lg:flex lg:w-1/2">{aside}</div>}
      </div>
    </div>
  );
}
