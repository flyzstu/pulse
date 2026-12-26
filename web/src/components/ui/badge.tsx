import type { ButtonHTMLAttributes, HTMLAttributes, ReactNode } from "react";
import { Check } from "lucide-react";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "@/utils";

const badgeVariants = cva(
  "inline-flex items-center gap-1 rounded-full border px-2 py-px text-xs font-medium leading-[18px] whitespace-nowrap",
  {
    variants: {
      variant: {
        low: "border-transparent bg-surface-high text-on-surface-variant",
        normal: "border-outline-variant bg-surface-lowest text-on-surface-variant",
        high: "border-transparent bg-warning-container text-on-warning-container",
        critical: "border-transparent bg-error-container text-on-error-container",
        brand: "border-transparent bg-primary-container text-on-primary-container",
        success: "border-transparent bg-success-container text-on-success-container",
        tertiary: "border-transparent bg-tertiary-container text-on-tertiary-container",
        neutral: "border-outline-variant bg-transparent text-on-surface-variant",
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

export interface ChipProps
  extends ButtonHTMLAttributes<HTMLButtonElement> {
  selected?: boolean;
  leadingIcon?: ReactNode;
  trailingIcon?: ReactNode;
}

export function Chip({
  selected = false,
  leadingIcon,
  trailingIcon,
  className,
  type,
  children,
  ...props
}: ChipProps) {
  return (
    <button
      type={type ?? "button"}
      aria-pressed={selected}
      className={cn(
        "inline-flex min-h-8 items-center gap-1.5 rounded-lg border px-3 py-1 text-label-md font-medium whitespace-nowrap md-state-layer transition-colors",
        selected
          ? "border-transparent bg-secondary-container text-on-secondary-container"
          : "border-outline-variant bg-transparent text-on-surface-variant",
        className,
      )}
      {...props}
    >
      {selected && !leadingIcon ? <Check className="size-3.5 shrink-0" aria-hidden /> : leadingIcon}
      {children}
      {trailingIcon}
    </button>
  );
}

const DOT: Record<string, string> = {
  low: "bg-on-surface-variant/60",
  normal: "bg-primary",
  high: "bg-warning",
  critical: "bg-error",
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
      className={cn("size-1.5 shrink-0 rounded-full", DOT[priority] ?? "bg-on-surface-variant/60", className)}
      aria-label={label}
      role="img"
    />
  );
}

export { badgeVariants };
