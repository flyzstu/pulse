import type { HTMLAttributes } from "react";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "@/utils";

const badgeVariants = cva(
  "inline-flex items-center gap-1 rounded-full border px-2 py-px text-[11px] font-medium leading-[18px] whitespace-nowrap",
  {
    variants: {
      variant: {
        low: "border-transparent bg-surface-muted text-ink-secondary",
        normal: "border-line-strong bg-surface text-ink-secondary",
        high: "border-transparent bg-warning-soft text-warning",
        critical: "border-transparent bg-danger-soft text-danger",
        brand: "border-transparent bg-brand-soft text-brand",
        success: "border-transparent bg-success-soft text-success",
        neutral: "border-line-strong bg-transparent text-ink-secondary",
      },
    },
    defaultVariants: { variant: "neutral" },
  },
);

export interface BadgeProps
  extends HTMLAttributes<HTMLSpanElement>,
    VariantProps<typeof badgeVariants> {}

export function Badge({ className, variant, ...props }: BadgeProps) {
  return <span className={cn(badgeVariants({ variant }), className)} {...props} />;
}

const DOT: Record<string, string> = {
  low: "bg-ink-tertiary",
  normal: "bg-brand",
  high: "bg-warning",
  critical: "bg-danger",
};

/** Tiny colored dot used in the message list — quieter than a full badge. */
export function PriorityDot({
  priority,
  className,
  label,
}: {
  priority: string;
  className?: string;
  /** Localized accessible name, e.g. "high priority". */
  label: string;
}) {
  return (
    <span
      className={cn("size-1.5 shrink-0 rounded-full", DOT[priority] ?? "bg-ink-tertiary", className)}
      aria-label={label}
      role="img"
    />
  );
}

export { badgeVariants };
