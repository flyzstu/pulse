import { useEffect, type ComponentPropsWithRef } from "react";
import { cn } from "@/utils";

const baseField =
  "w-full rounded-xl border border-outline bg-surface-lowest px-3.5 text-[16px] md:text-body-md text-on-surface placeholder:text-on-surface-variant/70 transition-colors focus:border-primary focus:outline-none focus:ring-1 focus:ring-primary disabled:opacity-45";

const errorField = "border-error focus:border-error focus:ring-error";

export function Input({
  className,
  error,
  ...props
}: ComponentPropsWithRef<"input"> & { error?: boolean }) {
  return (
    <input
      className={cn(baseField, "min-h-11", error && errorField, className)}
      {...props}
    />
  );
}

export function Textarea({
  className,
  error,
  ...props
}: ComponentPropsWithRef<"textarea"> & { error?: boolean }) {
  return (
    <textarea
      className={cn(baseField, "py-2.5 min-h-20 resize-y", error && errorField, className)}
      {...props}
    />
  );
}

export function Select({
  className,
  error,
  ...props
}: ComponentPropsWithRef<"select"> & { error?: boolean }) {
  return (
    <select
      className={cn(
        baseField,
        "min-h-11 appearance-none bg-no-repeat pr-8",
        error && errorField,
        className,
      )}
      style={{
        backgroundImage:
          "url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='16' height='16' viewBox='0 0 24 24' fill='none' stroke='%2394a3b8' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m6 9 6 6 6-6'/%3E%3C/svg%3E\")",
        backgroundPosition: "right 10px center",
      }}
      {...props}
    />
  );
}

export function Label({ className, ...props }: ComponentPropsWithRef<"label">) {
  return (
    <label
      className={cn("mb-1.5 block text-label-lg text-on-surface-variant", className)}
      {...props}
    />
  );
}

export function Field({
  label,
  hint,
  error,
  children,
  htmlFor,
}: {
  label: string;
  hint?: string;
  error?: string;
  children: React.ReactNode;
  htmlFor?: string;
}) {
  return (
    <div>
      <Label htmlFor={htmlFor}>{label}</Label>
      {children}
      {error ? (
        <p className="mt-1.5 text-label-md text-error" role="alert">
          {error}
        </p>
      ) : hint ? (
        <p className="mt-1.5 text-label-md text-on-surface-variant">{hint}</p>
      ) : null}
    </div>
  );
}

export function useLockBodyScroll(locked: boolean) {
  useEffect(() => {
    if (!locked) return;
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = prev;
    };
  }, [locked]);
}
