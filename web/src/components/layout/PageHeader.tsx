import type { ReactNode } from "react";

/** Shared page header for secondary pages. */
export function PageHeader({
  title,
  description,
  action,
}: {
  title: string;
  description?: string;
  action?: ReactNode;
}) {
  return (
    <div className="flex items-start justify-between gap-3 pb-1">
      <div>
        <h1 className="text-[17px] font-semibold text-ink">{title}</h1>
        {description ? <p className="mt-0.5 text-[13px] text-ink-secondary">{description}</p> : null}
      </div>
      {action}
    </div>
  );
}

/** Content wrapper constraining secondary pages to a readable measure. */
export function PageBody({ children, wide }: { children: ReactNode; wide?: boolean }) {
  return (
    <div className={`mx-auto w-full px-4 py-4 md:px-6 md:py-6 ${wide ? "max-w-4xl" : "max-w-2xl"}`}>
      {children}
    </div>
  );
}
