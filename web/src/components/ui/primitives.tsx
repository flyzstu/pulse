import { useEffect, useState } from "react";
import * as RadixDialog from "@radix-ui/react-dialog";
import * as RadixSwitch from "@radix-ui/react-switch";
import * as RadixTooltip from "@radix-ui/react-tooltip";
import { X } from "lucide-react";
import { cn } from "@/utils";
import { useToasts } from "@/stores/toasts";
import { useT } from "@/i18n";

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
        <RadixDialog.Overlay className="fixed inset-0 z-50 bg-black/40 backdrop-blur-[2px] animate-fade-in" />
        <div
          className={cn(
            "fixed inset-0 z-50 flex items-end justify-center sm:items-center sm:p-6",
            sheet ? "" : "sm:items-center",
          )}
        >
          <RadixDialog.Content
            className={cn(
              "relative w-full bg-surface-raised shadow-pop outline-none animate-pop-in",
              "max-h-[88dvh] overflow-y-auto rounded-t-xl sm:rounded-xl",
              wide ? "sm:max-w-2xl" : "sm:max-w-md",
            )}
          >
            <div className={cn("flex flex-col", sheet && "pb-safe")}>
              <div className="flex items-start justify-between gap-4 px-5 pt-5 sm:pt-6">
                <div>
                  <RadixDialog.Title className="text-lg font-semibold text-ink">
                    {title}
                  </RadixDialog.Title>
                  {description ? (
                    <RadixDialog.Description className="mt-0.5 text-base text-ink-secondary">
                      {description}
                    </RadixDialog.Description>
                  ) : null}
                </div>
                <RadixDialog.Close
                  className="rounded-md p-1.5 text-ink-tertiary hover:bg-hover hover:text-ink"
                  aria-label={t("common.close")}
                >
                  <X className="size-4" />
                </RadixDialog.Close>
              </div>
              <div className="px-5 py-5">{children}</div>
            </div>
            {sheet ? <div className="pointer-events-none absolute left-1/2 top-2 h-1 w-9 -translate-x-1/2 rounded-full bg-line-strong sm:hidden" /> : null}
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
        "relative h-[26px] w-[44px] shrink-0 rounded-full border border-transparent transition-colors duration-150",
        checked ? "bg-success" : "bg-line-strong",
        disabled && "cursor-not-allowed opacity-50",
      )}
    >
      <RadixSwitch.Thumb className="block size-[22px] translate-x-[1px] rounded-full bg-white shadow-sm transition-transform duration-150 data-[state=checked]:translate-x-[19px]" />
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
        <span className="block text-base font-medium text-ink">{label}</span>
        {description ? <span className="mt-0.5 block text-xs text-ink-secondary">{description}</span> : null}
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
          className="z-[60] max-w-56 rounded-md bg-surface-raised px-2.5 py-1.5 text-xs text-ink shadow-pop border border-line animate-fade-in"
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
        "inline-flex rounded-lg bg-surface-muted p-0.5",
        wrap && "flex flex-wrap",
        className,
      )}
      role="tablist"
    >
      {options.map((opt) => (
        <button
          key={opt.value}
          role="tab"
          aria-selected={value === opt.value}
          onClick={() => onChange(opt.value)}
          className={cn(
            "inline-flex items-center justify-center gap-1.5 rounded-[7px] px-3 py-1.5 text-base font-medium transition-all duration-150",
            value === opt.value
              ? "bg-surface text-ink shadow-card"
              : "text-ink-secondary hover:text-ink",
          )}
        >
          {opt.icon ? <opt.icon className="size-3.5" /> : null}
          {opt.label}
        </button>
      ))}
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
        <button
          onClick={() => onOpenChange(false)}
          className="h-9 rounded-md border border-line-strong px-3.5 text-base font-medium text-ink-secondary hover:bg-hover"
        >
          {t("common.cancel")}
        </button>
        <button
          onClick={() => {
            onConfirm();
            onOpenChange(false);
          }}
          className={cn(
            "h-9 rounded-md px-3.5 text-base font-medium text-white",
            destructive ? "bg-danger hover:brightness-95" : "bg-brand hover:bg-brand-strong",
          )}
        >
          {confirmLabel}
        </button>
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
    <div className="pointer-events-none fixed inset-x-0 bottom-24 z-[70] flex flex-col items-center gap-2 px-4 sm:bottom-6 sm:items-end sm:px-6">
      {toasts.map((t) => (
        <div
          key={t.id}
          className={cn(
            "pointer-events-auto flex items-center gap-3 rounded-full border px-4 py-2 text-sm font-medium shadow-pop animate-pop-in backdrop-blur-xl",
            t.tone === "error"
              ? "border-danger/30 bg-danger-soft text-danger"
              : "border-line bg-surface-raised/95 text-ink",
          )}
        >
          <span>{t.message}</span>
          {t.action ? (
            <button
              onClick={t.action.onClick}
              className="font-medium text-brand hover:underline"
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
}: {
  title?: string;
  action?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <section className={cn("rounded-2xl border border-line/80 bg-surface shadow-card", className)}>
      {title ? (
        <header className="flex items-center justify-between gap-3 border-b border-line/80 px-4 py-3">
          <h2 className="text-base font-semibold text-ink">{title}</h2>
          {action}
        </header>
      ) : null}
      <div className="p-4">{children}</div>
    </section>
  );
}

/* --------------------------------- Misc ----------------------------------- */

export function Spinner({ className }: { className?: string }) {
  return (
    <span
      className={cn(
        "inline-block size-4 animate-spin rounded-full border-2 border-line-strong border-t-brand",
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
