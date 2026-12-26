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
        <h1 className="hidden text-headline-sm font-medium text-on-surface md:block">{title}</h1>
        {description ? (
          <p className="text-body-md text-on-surface-variant md:mt-1">{description}</p>
        ) : null}
      </div>
      {action ? <div className="shrink-0">{action}</div> : null}
    </div>
  );
}

/** Content wrapper constraining secondary pages to a readable measure. */
export function PageBody({ children, wide }: { children: ReactNode; wide?: boolean }) {
  return (
    <div className={`mx-auto w-full px-4 py-4 md:px-6 md:py-6 ${wide ? "max-w-5xl" : "max-w-3xl"}`}>
      {children}
    </div>
  );
}
