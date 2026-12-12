import {
  forwardRef, useId, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode,
  type SelectHTMLAttributes,
} from "react";
import { formatMoney } from "@fp/shared";
import type { Money, OrderStatus } from "@fp/api";
import { Icon, type IconName } from "./Icon";
import { STATUS_LABEL } from "./status";

export const cx = (...a: (string | false | undefined | null)[]) => a.filter(Boolean).join(" ");

type Variant = "primary" | "secondary" | "tertiary" | "ghost" | "outline" | "destructive";
type ButtonSize = "sm" | "md" | "lg";
const variants: Record<Variant, string> = {
  primary: "bg-action text-white hover:bg-action-hover active:bg-action-active",
  secondary: "bg-secondary text-ink hover:bg-hover",
  tertiary: "bg-highlight text-success-strong hover:bg-success-soft hover:text-ink",
  ghost: "text-ink hover:bg-secondary",
  outline: "border border-control bg-white text-ink hover:bg-secondary",
  destructive: "bg-error-strong text-white hover:bg-action",
};
const sizes: Record<ButtonSize, string> = {
  sm: "min-h-9 px-3 text-sm",
  md: "min-h-[var(--lt-tap)] px-4 text-sm",
  lg: "min-h-[var(--lt-tap-cta)] px-6 text-base",
};

export function buttonStyle(variant: Variant = "primary", size: ButtonSize = "md", className?: string) {
  return cx(
    "inline-flex shrink-0 cursor-pointer items-center justify-center gap-2 rounded-input text-center font-semibold transition-colors duration-[var(--lt-dur-fast)] disabled:pointer-events-none disabled:border-transparent disabled:bg-[var(--color-disabled-background)] disabled:text-[var(--color-disabled-text)]",
    sizes[size], variants[variant], className,
  );
}

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant;
  size?: ButtonSize;
  cta?: boolean;
  loading?: boolean;
}

export function Button({ variant, size, cta, loading, className, children, disabled, ...props }: ButtonProps) {
  return (
    <button type="button" {...props} disabled={disabled || loading} aria-busy={loading || undefined}
      className={buttonStyle(variant, size ?? (cta ? "lg" : "md"), className)}>
      {loading ? <span aria-hidden className="size-4 shrink-0 animate-spin rounded-full border-2 border-current border-r-transparent motion-reduce:animate-none" /> : null}
      {children}
    </button>
  );
}

export function IconButton({ icon, label, className, ...props }: Omit<ButtonProps, "children" | "size"> & { icon: IconName; label: string }) {
  return (
    <Button variant="ghost" aria-label={label} {...props} className={cx("size-11 !px-0", className)}>
      <Icon name={icon} />
    </Button>
  );
}

interface FieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string;
  error?: string | null;
  hint?: string;
  icon?: IconName;
  prefix?: string;
  hideLabel?: boolean;
}

export const Field = forwardRef<HTMLInputElement, FieldProps>(function Field(
  { label, error, hint, icon, prefix, hideLabel, className, id: customId, "aria-describedby": describedBy, ...props }, ref,
) {
  const generatedId = useId();
  const id = customId ?? generatedId;
  const messageId = error || hint ? `${id}-message` : undefined;
  const prefixId = prefix ? `${id}-prefix` : undefined;
  return (
    <div className={cx("min-w-0", className)}>
      <label htmlFor={id} className={hideLabel ? "sr-only" : "mb-1.5 block text-sm font-semibold"}>{label}</label>
      <div className="relative">
        {prefix ? <span id={prefixId} className="pointer-events-none absolute start-3 top-1/2 -translate-y-1/2 text-muted">{prefix}</span>
          : icon ? <Icon name={icon} className="pointer-events-none absolute start-3 top-1/2 -translate-y-1/2 text-muted" /> : null}
        <input ref={ref} id={id} {...props} aria-invalid={error ? true : props["aria-invalid"]}
          aria-describedby={cx(describedBy, prefixId, messageId) || undefined} className={cx("fp-control", (prefix || icon) && "ps-10")} />
      </div>
      {error ? <p id={messageId} role="alert" className="mt-1 text-sm font-medium text-error-strong">{error}</p>
        : hint ? <p id={messageId} className="mt-1 text-sm text-muted">{hint}</p> : null}
    </div>
  );
});

export const SearchInput = forwardRef<HTMLInputElement, Omit<FieldProps, "icon" | "type">>(function SearchInput(props, ref) {
  return <Field {...props} ref={ref} type="search" icon="search" />;
});

export function Select({ label, children, className, id: customId, ...props }: SelectHTMLAttributes<HTMLSelectElement> & { label: string }) {
  const generatedId = useId();
  const id = customId ?? generatedId;
  return (
    <div className={cx("min-w-0", className)}>
      <label htmlFor={id} className="mb-1.5 block text-sm font-semibold">{label}</label>
      <select id={id} {...props} className="fp-control">{children}</select>
    </div>
  );
}

export function Chip({ pressed, className, ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { pressed?: boolean }) {
  return (
    <button type="button" {...props} aria-pressed={pressed} className={cx(
      "inline-flex min-h-10 shrink-0 items-center justify-center gap-2 rounded-full bg-secondary px-4 text-sm font-semibold text-ink transition-colors duration-[var(--lt-dur-fast)] hover:bg-hover aria-pressed:bg-action aria-pressed:text-white aria-selected:bg-action aria-selected:text-white aria-current:bg-action aria-current:text-white",
      className,
    )} />
  );
}

export function Price({ money, className, big }: { money: Money; className?: string; big?: boolean }) {
  return <span className={cx("fp-financial inline-block whitespace-nowrap font-bold", big ? "text-2xl" : "text-base", className)}>{formatMoney(money.amount, money.currency)}</span>;
}

export function Surface({ children, className, as: As = "section" }: { children: ReactNode; className?: string; as?: "section" | "div" | "article" }) {
  return <As className={cx("min-w-0 rounded-card border border-line bg-white p-4 md:p-6", className)}>{children}</As>;
}

const tones = {
  neutral: "bg-secondary text-ink",
  ok: "bg-success-soft text-success-strong",
  warn: "bg-warning-soft text-warning-strong",
  hot: "bg-error-soft text-error-strong",
  info: "bg-info-soft text-info-strong",
};

export function Notice({ tone = "error", children, className }: { tone?: "error" | "info" | "success" | "warning"; children: ReactNode; className?: string }) {
  const style = { error: "hot", info: "info", success: "ok", warning: "warn" } as const;
  return (
    <div role={tone === "error" ? "alert" : "status"} className={cx("break-words rounded-input px-4 py-3 text-sm font-medium", tones[style[tone]], className)}>
      {children}
    </div>
  );
}

export function Spinner({ label = "Загрузка…" }: { label?: string }) {
  return (
    <div role="status" className="flex items-center gap-3 py-6 text-muted">
      <span aria-hidden className="size-5 animate-spin rounded-full border-2 border-current border-t-transparent motion-reduce:animate-none" />
      <span>{label}</span>
    </div>
  );
}

const statusTone: Partial<Record<OrderStatus, keyof typeof tones>> = {
  accepted: "info",
  cooking: "warn",
  ready: "ok",
  on_delivery: "info",
  delivered: "ok",
  handed_over: "ok",
  closed: "ok",
  cancelled: "hot",
  not_received: "hot",
};

export function StatusPill({ status }: { status: OrderStatus }) {
  return <Badge tone={statusTone[status]}>{STATUS_LABEL[status]}</Badge>;
}

export function PageTitle({ children, sub, actions }: { children: ReactNode; sub?: ReactNode; actions?: ReactNode }) {
  return (
    <header className="mb-5 flex flex-wrap items-start justify-between gap-3">
      <div className="min-w-0">
        <h1 className="text-2xl font-bold md:text-[length:var(--lt-fs-h1)]">{children}</h1>
        {sub ? <p className="mt-2 max-w-prose text-muted">{sub}</p> : null}
      </div>
      {actions}
    </header>
  );
}

export function Empty({ title, children, page }: { title: string; children?: ReactNode; page?: boolean }) {
  const Title = page ? "h1" : "p";
  return (
    <div className="rounded-card border border-line bg-white px-4 py-10 text-center md:px-8">
      <Title className="text-xl font-semibold">{title}</Title>
      {children ? <div className="mx-auto mt-2 max-w-prose text-muted">{children}</div> : null}
    </div>
  );
}

export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cx("rounded-tile bg-secondary", className)} />;
}

export function QtyStepper({ value, onInc, onDec, busy, label, max = 99 }: {
  value: number; onInc: () => void; onDec: () => void; busy?: boolean; label: string; max?: number;
}) {
  return (
    <div role="group" aria-label={label} className="inline-flex max-w-full items-center rounded-input bg-secondary">
      <IconButton icon="minus" label={`Меньше: ${label}`} onClick={onDec} disabled={busy} className="hover:bg-hover" />
      <output aria-live="polite" className="fp-financial min-w-6 text-center font-semibold">{value}</output>
      <IconButton icon="plus" label={`Больше: ${label}`} onClick={onInc} disabled={busy || value >= max} className="hover:bg-hover" />
    </div>
  );
}

export function Badge({ tone = "neutral", children, className }: { tone?: keyof typeof tones; children: ReactNode; className?: string }) {
  return <span className={cx("inline-flex w-fit max-w-full items-center gap-1 rounded-full px-2.5 py-1 text-xs font-semibold leading-4", tones[tone], className)}>{children}</span>;
}

export function Tabs({ label, items, selected, onChange, panelId, className }: {
  label: string; items: { id: string; label: ReactNode }[]; selected: string;
  onChange: (id: string) => void; panelId: string; className?: string;
}) {
  return (
    <div role="tablist" aria-label={label} className={cx("flex min-w-0 gap-1 overflow-x-auto px-1 py-1", className)} onKeyDown={(event) => {
      const current = items.findIndex((item) => item.id === selected);
      const last = items.length - 1;
      const next = {
        ArrowLeft: current <= 0 ? last : current - 1,
        ArrowRight: current >= last ? 0 : current + 1,
        Home: 0,
        End: last,
      }[event.key];
      if (next === undefined) return;
      const target = items[next];
      if (!target) return;
      event.preventDefault();
      event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]')[next]?.focus();
      onChange(target.id);
    }}>
      {items.map((item) => (
        <Chip key={item.id} id={`${panelId}-${item.id}`} role="tab" aria-controls={panelId} aria-selected={selected === item.id}
          tabIndex={selected === item.id ? 0 : -1} onClick={() => onChange(item.id)}>
          {item.label}
        </Chip>
      ))}
    </div>
  );
}

export function RadioOption({ name, value, checked, onChange, label, description, disabled }: {
  name: string; value: string; checked: boolean; onChange: () => void;
  label: string; description?: string; disabled?: boolean;
}) {
  const id = useId();
  return (
    <label className="flex min-h-[var(--lt-tap)] min-w-0 flex-1 cursor-pointer items-center gap-3 rounded-input border border-control bg-white px-3 py-2 has-checked:bg-highlight has-checked:border-success-strong has-disabled:cursor-not-allowed has-disabled:bg-secondary has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-[var(--color-focus)]">
      <input type="radio" name={name} value={value} checked={checked} onChange={onChange} disabled={disabled}
        aria-labelledby={`${id}-label`} aria-describedby={description ? `${id}-description` : undefined}
        className="sr-only" />
      <span aria-hidden="true" className={cx("grid size-5 shrink-0 place-items-center rounded-full border border-control bg-white",
        checked && "border-success-strong")}>
        {checked ? <span className="size-2.5 rounded-full bg-success-strong" /> : null}
      </span>
      <span className="min-w-0">
        <span id={`${id}-label`} className="block font-semibold">{label}</span>
        {description ? <span id={`${id}-description`} className="block text-sm text-muted">{description}</span> : null}
      </span>
    </label>
  );
}
