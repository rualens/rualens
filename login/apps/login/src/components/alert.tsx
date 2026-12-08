import { ExclamationCircleIcon, InformationCircleIcon } from "@heroicons/react/24/outline";
import { clsx } from "clsx";
import { ReactNode } from "react";

type Props = {
  children: ReactNode;
  type?: AlertType;
};

export enum AlertType {
  ALERT,
  INFO,
}

// RuaLens status colours, always next to an icon: alerts are errors, info is neutral.
const critical = "bg-critical-soft text-critical-ink";
const neutral = "bg-surface-2 text-ink-2";

export function Alert({ children, type = AlertType.ALERT }: Props) {
  return (
    <div
      className={clsx("flex scroll-px-40 flex-row items-start justify-center rounded-md py-2.5 pr-3", {
        [critical]: type === AlertType.ALERT,
        [neutral]: type === AlertType.INFO,
      })}
    >
      {type === AlertType.ALERT && <ExclamationCircleIcon className="mt-px mr-2 ml-3 h-4 w-4 flex-shrink-0" />}
      {type === AlertType.INFO && <InformationCircleIcon className="mt-px mr-2 ml-3 h-4 w-4 flex-shrink-0" />}
      <span className="w-full text-sm">{children}</span>
    </div>
  );
}
