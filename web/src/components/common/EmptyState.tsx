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
      <div className="mb-3.5 flex size-14 items-center justify-center rounded-2xl bg-secondary-container/70 text-on-secondary-container [&_svg]:size-6">
        {icon}
      </div>
      <p className="text-title-md text-on-surface">{title}</p>
      {description ? (
        <p className="mt-1.5 max-w-64 text-body-md text-on-surface-variant">{description}</p>
      ) : null}
      {action ? <div className="mt-4">{action}</div> : null}
    </div>
  );
}
