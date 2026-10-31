import type { ReactNode } from "react";
import { cn } from "@/utils";

export function EmptyState({
  icon,
  title,
  description,
  action,
  className,
}: {
  icon: ReactNode;
  title: string;
  description?: string;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex flex-col items-center justify-center px-6 py-14 text-center animate-fade-in", className)}>
      <div className="mb-3 flex size-11 items-center justify-center rounded-xl border border-line bg-surface text-ink-tertiary [&_svg]:size-5">
        {icon}
      </div>
      <p className="text-[13.5px] font-medium text-ink">{title}</p>
      {description ? (
        <p className="mt-1 max-w-60 text-[12.5px] leading-relaxed text-ink-secondary">{description}</p>
      ) : null}
      {action ? <div className="mt-4">{action}</div> : null}
    </div>
  );
}
