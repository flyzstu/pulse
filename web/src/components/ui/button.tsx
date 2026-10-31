import { forwardRef, type ButtonHTMLAttributes } from "react";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "@/utils";

const buttonVariants = cva(
  "inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-colors duration-150 select-none disabled:pointer-events-none disabled:opacity-45 active:scale-[0.99] [&_svg]:size-4 [&_svg]:shrink-0",
  {
    variants: {
      variant: {
        primary: "bg-brand text-white hover:bg-brand-strong",
        secondary:
          "border border-line-strong bg-surface text-ink hover:bg-hover active:bg-active",
        ghost: "text-ink-secondary hover:bg-hover hover:text-ink active:bg-active",
        danger: "bg-danger text-white hover:brightness-95",
        subtle: "bg-surface-muted text-ink-secondary hover:text-ink hover:bg-active",
      },
      size: {
        sm: "h-7 px-2.5 text-[12.5px]",
        md: "h-9 px-3 text-[13.5px]",
        lg: "h-11 px-4 text-[15px]",
        icon: "size-9",
        iconSm: "size-7",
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
