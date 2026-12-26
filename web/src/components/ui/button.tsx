import { forwardRef, type ButtonHTMLAttributes } from "react";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "@/utils";

const buttonVariants = cva(
  "inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-full font-medium transition-colors duration-150 select-none md-state-layer disabled:pointer-events-none disabled:opacity-38 [&_svg]:size-4 [&_svg]:shrink-0",
  {
    variants: {
      variant: {
        filled: "bg-primary text-on-primary",
        tonal: "bg-secondary-container text-on-secondary-container",
        outlined: "border border-outline bg-transparent text-primary",
        text: "bg-transparent text-primary",
        danger: "bg-error text-on-error",
        dangerTonal: "bg-error-container text-on-error-container",
        fab: "rounded-2xl bg-primary-container text-on-primary-container shadow-elev-2 hover:shadow-elev-3",
        /* Legacy aliases kept for callers not yet migrated. */
        primary: "bg-primary text-on-primary",
        secondary: "border border-outline bg-transparent text-primary",
        ghost: "bg-transparent text-on-surface-variant",
        subtle: "bg-secondary-container text-on-secondary-container",
      },
      size: {
        sm: "min-h-8 px-3 py-1 text-label-md",
        md: "min-h-10 px-4 py-2 text-label-lg",
        lg: "min-h-11 px-5 py-2.5 text-label-lg",
        icon: "size-10 p-0",
        iconSm: "size-8 p-0",
        fab: "min-h-14 px-4 gap-2 text-label-lg",
      },
    },
    defaultVariants: { variant: "secondary", size: "md" },
  },
);

export interface ButtonProps
  extends ButtonHTMLAttributes<HTMLButtonElement>,
    VariantProps<typeof buttonVariants> {}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { className, variant, size, type, ...props },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type ?? "button"}
      className={cn(buttonVariants({ variant, size }), className)}
      {...props}
    />
  );
});

export { buttonVariants };
