import { ChevronDown } from "lucide-react";
import {
  type ButtonHTMLAttributes,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  useState,
} from "react";

const narrow = () =>
  typeof window !== "undefined" && window.matchMedia?.("(max-width: 767px)").matches;

export function cx(...classes: (string | false | null | undefined)[]): string {
  return classes.filter(Boolean).join(" ");
}

export type Tone = "neutral" | "good" | "warn" | "bad" | "accent" | "hot";

export function Card({
  title,
  icon,
  actions,
  children,
  className,
  collapsible = false,
}: {
  title?: ReactNode;
  icon?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
  /** Starts folded on phones, so long tabs stay scannable. */
  collapsible?: boolean;
}) {
  const [open, setOpen] = useState(() => !collapsible || !narrow());
  const heading = (
    <>
      {icon}
      {title}
    </>
  );
  return (
    <section
      className={cx(
        "relative rounded-lg border border-rule bg-card/80 p-5 backdrop-blur-sm",
        "before:absolute before:inset-x-6 before:-top-px before:h-px",
        "before:bg-linear-to-r before:from-transparent before:via-accent/60 before:to-transparent",
        className,
      )}
    >
      {(title || actions) && (
        <header
          className={cx(
            open && "mb-4",
            "flex flex-wrap items-center justify-between gap-x-4 gap-y-2",
          )}
        >
          {title && (
            <h2 className="flex min-w-0 items-center gap-2 text-sm font-semibold uppercase tracking-[0.18em] text-accent">
              {collapsible ? (
                <button
                  type="button"
                  aria-expanded={open}
                  onClick={() => setOpen(!open)}
                  className="flex min-w-0 items-center gap-2 text-left uppercase"
                >
                  {heading}
                  <ChevronDown className={cx("size-4 transition", open && "rotate-180")} />
                </button>
              ) : (
                heading
              )}
            </h2>
          )}
          {open && actions}
        </header>
      )}
      {open && children}
    </section>
  );
}

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "secondary" | "ghost" | "hot" | "danger";
  size?: "md" | "sm";
  busy?: boolean;
};

export function Button({
  variant = "primary",
  size = "md",
  busy,
  className,
  children,
  ...rest
}: ButtonProps) {
  return (
    <button
      type="button"
      {...rest}
      disabled={rest.disabled || busy}
      className={cx(
        "inline-flex items-center justify-center gap-2 rounded-md font-semibold whitespace-nowrap",
        "transition disabled:cursor-not-allowed disabled:opacity-40 disabled:shadow-none",
        size === "md" ? "px-4 py-2 text-sm" : "px-2.5 py-1 text-xs",
        variant === "primary" && "bg-accent text-paper hover:bg-accent-strong hover:shadow-glow",
        variant === "hot" && "bg-hot text-paper hover:shadow-glow-hot",
        variant === "secondary" &&
          "border border-accent/40 text-accent hover:border-accent hover:bg-accent/10",
        variant === "ghost" && "px-2 py-1 text-muted hover:text-accent",
        variant === "danger" && "border border-bad/40 text-bad hover:border-bad hover:bg-bad/10",
        className,
      )}
    >
      {busy && <Spinner small />}
      {children}
    </button>
  );
}

const fieldClass =
  "w-full rounded-md border border-rule bg-paper/80 px-3 py-2 text-base text-ink placeholder:text-muted/60 focus:border-accent focus:shadow-glow focus:outline-none";

export function Field({
  label,
  hint,
  children,
}: {
  label: ReactNode;
  hint?: ReactNode;
  children: ReactNode;
}) {
  return (
    // biome-ignore lint/a11y/noLabelWithoutControl: the control is passed in as children
    <label className="block space-y-1">
      <span className="text-xs font-medium uppercase tracking-wider text-muted">{label}</span>
      {children}
      {hint && <span className="block text-xs text-muted">{hint}</span>}
    </label>
  );
}

export function Input(props: InputHTMLAttributes<HTMLInputElement>) {
  return <input {...props} className={cx(fieldClass, props.className)} />;
}

export function Select(props: SelectHTMLAttributes<HTMLSelectElement>) {
  return <select {...props} className={cx(fieldClass, props.className)} />;
}

export function Alert({ tone = "bad", children }: { tone?: "bad" | "good"; children: ReactNode }) {
  return (
    <p
      role={tone === "bad" ? "alert" : "status"}
      className={cx(
        "rounded-md border px-3 py-2 text-sm backdrop-blur-sm",
        tone === "bad" && "border-bad/50 bg-bad/10 text-bad",
        tone === "good" && "border-good/40 bg-good/10 text-good",
      )}
    >
      {children}
    </p>
  );
}

const toneText: Record<Tone, string> = {
  neutral: "border-rule text-muted",
  good: "border-good/40 bg-good/10 text-good",
  warn: "border-warn/40 bg-warn/10 text-warn",
  bad: "border-bad/50 bg-bad/10 text-bad",
  accent: "border-accent/40 bg-accent/10 text-accent",
  hot: "border-hot/40 bg-hot/10 text-hot",
};

export function Badge({ tone = "neutral", children }: { tone?: Tone; children: ReactNode }) {
  return (
    <span
      className={cx(
        "inline-flex items-center gap-1 whitespace-nowrap rounded border px-1.5 py-0.5 font-mono text-[0.68rem] font-medium uppercase tracking-wider",
        toneText[tone],
      )}
    >
      {children}
    </span>
  );
}

export function Bar({ value, max, tone }: { value: number; max: number; tone?: Tone }) {
  const ratio = max > 0 ? Math.min(1, value / max) : value > 0 ? 1 : 0;
  const auto: Tone = value > max ? "bad" : ratio > 0.85 ? "warn" : "accent";
  const color: Record<Tone, string> = {
    neutral: "bg-muted",
    good: "bg-good",
    warn: "bg-warn",
    bad: "bg-bad",
    accent: "bg-accent",
    hot: "bg-hot",
  };
  return (
    <div className="h-1 overflow-hidden rounded-full bg-rule">
      <div
        className={cx(
          "h-full rounded-full shadow-[0_0_8px_currentColor] transition-all",
          color[tone ?? auto],
        )}
        style={{ width: `${ratio * 100}%` }}
      />
    </div>
  );
}

export function Spinner({ small }: { small?: boolean }) {
  return (
    <span
      aria-hidden
      className={cx(
        "inline-block animate-spin rounded-full border-2 border-current border-r-transparent",
        small ? "size-3.5" : "size-6",
      )}
    />
  );
}

export function Loading() {
  return (
    <div className="flex justify-center py-16 text-accent">
      <Spinner />
    </div>
  );
}
