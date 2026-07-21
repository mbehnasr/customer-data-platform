"use client";

import {
  type ButtonHTMLAttributes,
  type ComponentType,
  createContext,
  type InputHTMLAttributes,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useState,
} from "react";

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "secondary";
};

export function Button({ className = "", variant = "primary", ...props }: ButtonProps) {
  const styles =
    variant === "primary"
      ? "bg-brand text-white shadow-sm hover:bg-brand-hover active:translate-y-px"
      : "border border-line-3 bg-surface text-ink hover:bg-surface-2 hover:border-line-3";
  return (
    <button
      className={`inline-flex items-center justify-center gap-1.5 rounded-lg px-3.5 py-2 text-sm font-medium transition-[background-color,border-color,transform,opacity] duration-150 outline-none focus-visible:ring-2 focus-visible:ring-brand/25 disabled:cursor-not-allowed disabled:opacity-50 ${styles} ${className}`}
      {...props}
    />
  );
}

export function Input({ className = "", ...props }: InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      className={`w-full rounded-lg border border-line-3 bg-surface px-3 py-2 text-sm text-ink outline-none transition duration-150 placeholder:text-ink-4 focus:border-brand focus:ring-2 focus:ring-brand/20 ${className}`}
      {...props}
    />
  );
}

export function Card({
  title,
  actions,
  children,
  className = "",
}: {
  title?: string;
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <section className={`rounded-xl border border-line bg-surface shadow-sm ${className}`}>
      {(title || actions) && (
        <header className="flex items-center justify-between border-b border-line-2 px-5 py-3.5">
          {title && <h2 className="text-sm font-semibold tracking-tight text-ink">{title}</h2>}
          {actions}
        </header>
      )}
      <div className="p-5">{children}</div>
    </section>
  );
}

export function Badge({ children, className = "" }: { children: ReactNode; className?: string }) {
  return (
    <span
      className={`inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium ${className}`}
    >
      {children}
    </span>
  );
}

// Skeleton is a pulsing placeholder sized to the content it stands in for — use
// instead of "Loading…" text so the layout doesn't jump when data arrives.
export function Skeleton({ className = "" }: { className?: string }) {
  return <div className={`animate-pulse rounded-md bg-surface-3 ${className}`} />;
}

// SkeletonRows renders n placeholder list rows matching the card list layout.
export function SkeletonRows({ rows = 3 }: { rows?: number }) {
  return (
    <div className="space-y-2.5">
      {Array.from({ length: rows }).map((_, i) => (
        <Skeleton key={i} className="h-14 w-full" />
      ))}
    </div>
  );
}

// Spinner is only for in-button pending states, never a page loader.
export function Spinner({ className = "" }: { className?: string }) {
  return (
    <svg className={`h-4 w-4 animate-spin ${className}`} viewBox="0 0 24 24" fill="none">
      <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" />
      <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8v4a4 4 0 00-4 4H4z" />
    </svg>
  );
}

// EmptyState is the designed "no data yet" affordance: guidance + optional action.
export function EmptyState({
  children,
  action,
  icon: Icon,
  title,
}: {
  children: ReactNode;
  action?: ReactNode;
  /** A lucide icon component, e.g. `icon={Users}`. */
  icon?: ComponentType<{ className?: string; strokeWidth?: number }>;
  title?: string;
}) {
  return (
    <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed border-line px-6 py-8 text-center">
      {Icon && (
        // Soft brand-tinted disc keeps the empty state feeling designed rather
        // than broken, without competing with real content.
        <span className="mb-1 flex h-11 w-11 items-center justify-center rounded-full bg-brand-tint text-brand-hover">
          <Icon className="h-5 w-5" strokeWidth={1.75} />
        </span>
      )}
      {title && <p className="text-sm font-medium text-ink">{title}</p>}
      <p className="max-w-sm text-sm text-ink-3">{children}</p>
      {action && <div className="mt-1">{action}</div>}
    </div>
  );
}

/** Headline metric for the overview dashboard. */
export function StatTile({
  label,
  icon: Icon,
  children,
  hint,
}: {
  label: string;
  icon?: ComponentType<{ className?: string; strokeWidth?: number }>;
  children: ReactNode;
  hint?: ReactNode;
}) {
  return (
    <div className="rounded-xl border border-line bg-surface p-4 shadow-sm transition-colors duration-150 hover:border-line-3">
      <div className="flex items-center gap-2 text-ink-3">
        {Icon && <Icon className="h-4 w-4" strokeWidth={1.75} />}
        <span className="text-xs font-medium uppercase tracking-wider">{label}</span>
      </div>
      <div className="mt-2 text-2xl font-semibold tracking-tight text-ink">{children}</div>
      {hint && <div className="mt-1 text-xs text-ink-4">{hint}</div>}
    </div>
  );
}

// --- Toasts: transient feedback for mutations ---

type Toast = { id: number; message: string; tone: "success" | "error" };
type ToastCtx = { push: (message: string, tone?: Toast["tone"]) => void };

const ToastContext = createContext<ToastCtx | null>(null);

export function useToast(): ToastCtx {
  const ctx = useContext(ToastContext);
  // A no-op fallback keeps components usable outside a provider (e.g. tests).
  return ctx ?? { push: () => {} };
}

export function Toaster({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);

  const push = useCallback((message: string, tone: Toast["tone"] = "success") => {
    setToasts((t) => [...t, { id: Date.now() + Math.random(), message, tone }]);
  }, []);

  return (
    <ToastContext.Provider value={{ push }}>
      {children}
      <div className="pointer-events-none fixed bottom-4 right-4 z-50 flex flex-col gap-2">
        {toasts.map((t) => (
          <ToastItem key={t.id} toast={t} onDone={() => setToasts((ts) => ts.filter((x) => x.id !== t.id))} />
        ))}
      </div>
    </ToastContext.Provider>
  );
}

function ToastItem({ toast, onDone }: { toast: Toast; onDone: () => void }) {
  const [shown, setShown] = useState(false);
  useEffect(() => {
    const enter = requestAnimationFrame(() => setShown(true));
    const exit = setTimeout(() => setShown(false), 3200);
    const done = setTimeout(onDone, 3450);
    return () => {
      cancelAnimationFrame(enter);
      clearTimeout(exit);
      clearTimeout(done);
    };
  }, [onDone]);

  return (
    <div
      className={`pointer-events-auto flex items-center gap-2 rounded-lg border px-3.5 py-2.5 text-sm shadow-md transition-all duration-200 ${
        shown ? "translate-y-0 opacity-100" : "translate-y-1 opacity-0"
      } ${
        toast.tone === "error"
          ? "border-danger-line bg-danger-bg text-danger-fg"
          : "border-ok-line bg-ok-bg text-ok-fg"
      }`}
    >
      <span
        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
          toast.tone === "error" ? "bg-danger-bg0" : "bg-ok-bg0"
        }`}
      />
      {toast.message}
    </div>
  );
}
