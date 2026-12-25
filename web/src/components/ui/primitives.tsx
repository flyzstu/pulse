import { useEffect, useState } from "react";
import * as RadixDialog from "@radix-ui/react-dialog";
import * as RadixSwitch from "@radix-ui/react-switch";
import * as RadixTooltip from "@radix-ui/react-tooltip";
import { Check, X } from "lucide-react";
import { cn } from "@/utils";
import { useToasts } from "@/stores/toasts";
import { useT } from "@/i18n";
import { Button } from "./button";

/* --------------------------------- Dialog --------------------------------- */

interface ModalProps extends RadixDialog.DialogProps {
  title: string;
  description?: string;
  children?: React.ReactNode;
  /** Bottom sheet on mobile, centered dialog on desktop. */
  sheet?: boolean;
  wide?: boolean;
}

export function Modal({ title, description, children, sheet = false, wide = false, ...props }: ModalProps) {
  const t = useT();
  return (
    <RadixDialog.Root {...props}>
      <RadixDialog.Portal>
        <RadixDialog.Overlay className="fixed inset-0 z-50 bg-black/45 animate-fade-in" />
        <div
          className={cn(
            "fixed inset-0 z-50 flex items-end justify-center sm:items-center sm:p-6",
            sheet ? "" : "sm:items-center",
          )}
        >
          <RadixDialog.Content
            className={cn(
              "relative w-full bg-surface-high shadow-elev-3 outline-none animate-pop-in",
              "max-h-[88dvh] overflow-y-auto rounded-t-[28px] sm:rounded-[28px]",
              wide ? "sm:max-w-2xl" : "sm:max-w-md",
            )}
          >
            <div className={cn("flex flex-col", sheet && "pb-safe")}>
              <div className="flex items-start justify-between gap-4 px-6 pt-6">
                <div>
                  <RadixDialog.Title className="text-title-lg font-medium text-on-surface">
                    {title}
                  </RadixDialog.Title>
                  {description ? (
                    <RadixDialog.Description className="mt-1 text-body-md text-on-surface-variant">
                      {description}
                    </RadixDialog.Description>
                  ) : null}
                </div>
                <RadixDialog.Close
                  className="size-9 rounded-full flex items-center justify-center text-on-surface-variant md-state-layer"
                  aria-label={t("common.close")}
                >
                  <X className="size-4" />
                </RadixDialog.Close>
              </div>
              <div className="px-6 py-5">{children}</div>
            </div>
            {sheet ? (
              <div className="pointer-events-none absolute left-1/2 top-2 h-1 w-8 -translate-x-1/2 rounded-full bg-on-surface-variant/40 sm:hidden" />
            ) : null}
          </RadixDialog.Content>
        </div>
      </RadixDialog.Portal>
    </RadixDialog.Root>
  );
}

/* --------------------------------- Switch --------------------------------- */

export function Switch({
  checked,
  onCheckedChange,
  disabled,
  id,
}: {
  checked: boolean;
  onCheckedChange: (v: boolean) => void;
  disabled?: boolean;
  id?: string;
}) {
  return (
    <RadixSwitch.Root
      id={id}
      checked={checked}
      onCheckedChange={onCheckedChange}
      disabled={disabled}
      className={cn(
        "relative inline-flex h-7 w-12 shrink-0 items-center rounded-full border-2 transition-colors duration-200",
        checked ? "border-transparent bg-primary" : "border-outline bg-surface-highest",
        disabled && "cursor-not-allowed opacity-50",
      )}
    >
      <RadixSwitch.Thumb
        className={cn(
          "flex items-center justify-center rounded-full transition-all duration-200",
          checked
            ? "size-[22px] translate-x-[21px] bg-on-primary text-primary"
            : "size-3.5 translate-x-[5px] bg-outline",
        )}
      >
        {checked ? <Check className="size-3.5 stroke-[2.75]" aria-hidden /> : null}
      </RadixSwitch.Thumb>
    </RadixSwitch.Root>
  );
}

export function SwitchRow({
  label,
  description,
  checked,
  onCheckedChange,
  disabled,
}: {
  label: string;
  description?: string;
  checked: boolean;
  onCheckedChange: (v: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <label className={cn("flex items-center justify-between gap-4 py-2.5", disabled ? "opacity-50" : "cursor-pointer")}>
      <span>
        <span className="block text-body-lg font-medium text-on-surface">{label}</span>
        {description ? (
          <span className="mt-0.5 block text-body-md text-on-surface-variant">{description}</span>
        ) : null}
      </span>
      <Switch checked={checked} onCheckedChange={onCheckedChange} disabled={disabled} />
    </label>
  );
}

/* --------------------------------- Tooltip -------------------------------- */

export function TooltipProvider({ children }: { children: React.ReactNode }) {
  return (
    <RadixTooltip.Provider delayDuration={300} skipDelayDuration={100}>
      {children}
    </RadixTooltip.Provider>
  );
}

export function Tip({ content, children }: { content: string; children: React.ReactNode }) {
  return (
    <RadixTooltip.Root>
      <RadixTooltip.Trigger asChild>{children}</RadixTooltip.Trigger>
      <RadixTooltip.Portal>
        <RadixTooltip.Content
          sideOffset={6}
          className="z-[60] max-w-56 rounded-md bg-inverse-surface px-2.5 py-1.5 text-label-md text-inverse-on-surface shadow-elev-2 animate-fade-in"
        >
          {content}
        </RadixTooltip.Content>
      </RadixTooltip.Portal>
    </RadixTooltip.Root>
  );
}

/* ------------------------------- Segmented -------------------------------- */

export function Segmented<T extends string>({
  value,
  onChange,
  options,
  className,
  wrap = false,
}: {
  value: T;
  onChange: (v: T) => void;
  options: Array<{ value: T; label: string; icon?: React.ComponentType<{ className?: string }> }>;
  className?: string;
  wrap?: boolean;
}) {
  return (
    <div
      className={cn(
        "inline-flex rounded-full border border-outline overflow-hidden divide-x divide-outline",
        wrap && "flex flex-wrap rounded-2xl",
        className,
      )}
      role="tablist"
    >
      {options.map((opt) => {
        const selected = value === opt.value;
        return (
          <button
            key={opt.value}
            type="button"
            role="tab"
            aria-selected={selected}
            onClick={() => onChange(opt.value)}
            className={cn(
              "inline-flex min-h-9 items-center justify-center gap-1.5 px-3.5 py-1.5 text-label-lg md-state-layer transition-colors",
              selected
                ? "bg-secondary-container text-on-secondary-container font-semibold"
                : "bg-transparent text-on-surface",
            )}
          >
            {opt.icon ? (
              <opt.icon className="size-3.5" />
            ) : selected ? (
              <Check className="size-3.5 shrink-0" aria-hidden />
            ) : null}
            {opt.label}
          </button>
        );
      })}
    </div>
  );
}

/* ------------------------------- Confirm ---------------------------------- */

export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  destructive,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  confirmLabel: string;
  destructive?: boolean;
  onConfirm: () => void;
}) {
  const t = useT();
  return (
    <Modal open={open} onOpenChange={onOpenChange} title={title} description={description}>
      <div className="flex justify-end gap-2">
        <Button variant="text" onClick={() => onOpenChange(false)}>
          {t("common.cancel")}
        </Button>
        <Button
          variant={destructive ? "danger" : "filled"}
          onClick={() => {
            onConfirm();
            onOpenChange(false);
          }}
        >
          {confirmLabel}
        </Button>
      </div>
    </Modal>
  );
}

/* -------------------------------- Toaster --------------------------------- */

function useToaster() {
  return useToasts((s) => s.toasts);
}

export function Toaster() {
  const toasts = useToaster();
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-[calc(72px+env(safe-area-inset-bottom))] z-[70] flex flex-col items-center gap-2 px-4 sm:bottom-6 sm:items-end sm:px-6">
      {toasts.map((t) => (
        <div
          key={t.id}
          className={cn(
            "pointer-events-auto flex items-center gap-3 rounded-md px-4 py-2.5 text-body-md font-medium shadow-elev-3 animate-pop-in",
            t.tone === "error"
              ? "bg-error-container text-on-error-container"
              : "bg-inverse-surface text-inverse-on-surface",
          )}
        >
          <span>{t.message}</span>
          {t.action ? (
            <button
              type="button"
              onClick={t.action.onClick}
              className={cn(
                "font-semibold",
                t.tone === "error"
                  ? "text-on-error-container underline"
                  : "text-inverse-primary hover:underline",
              )}
            >
              {t.action.label}
            </button>
          ) : null}
        </div>
      ))}
    </div>
  );
}

/* ------------------------------ Page header ------------------------------- */

export function SectionCard({
  title,
  action,
  children,
  className,
  variant = "filled",
}: {
  title?: string;
  action?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
  variant?: "filled" | "outlined" | "elevated";
}) {
  return (
    <section
      className={cn(
        "rounded-2xl",
        variant === "filled" && "bg-surface-low",
        variant === "outlined" && "border border-outline-variant bg-surface",
        variant === "elevated" && "bg-surface-low shadow-elev-1",
        className,
      )}
    >
      {title ? (
        <header className="flex items-center justify-between gap-3 px-5 pt-4 pb-2">
          <h2 className="text-title-md font-medium text-on-surface">{title}</h2>
          {action}
        </header>
      ) : null}
      <div className={cn("p-5", title && "pt-2")}>{children}</div>
    </section>
  );
}

/* --------------------------------- Misc ----------------------------------- */

export function Spinner({ className }: { className?: string }) {
  return (
    <span
      className={cn(
        "inline-block size-4 animate-spin rounded-full border-2 border-outline-variant border-t-primary",
        className,
      )}
      role="status"
      aria-label="Loading"
    />
  );
}

export function useDelayedFlag(ms = 300) {
  const [flag, setFlag] = useState(false);
  useEffect(() => {
    const t = window.setTimeout(() => setFlag(true), ms);
    return () => window.clearTimeout(t);
  }, [ms]);
  return flag;
}
