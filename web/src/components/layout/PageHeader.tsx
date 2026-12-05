import type { ReactNode } from "react";

/** Shared page header for secondary pages (mobile top bar already renders the title). */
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
      <div className="min-w-0">
        <h1 className="hidden text-xl font-semibold text-ink md:block">{title}</h1>
        {description ? <p className="text-sm text-ink-secondary md:mt-0.5 md:text-base">{description}</p> : null}
      </div>
      {action ? <div className="shrink-0">{action}</div> : null}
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
