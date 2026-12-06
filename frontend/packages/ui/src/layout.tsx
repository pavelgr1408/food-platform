import type { ComponentPropsWithoutRef, ReactNode } from "react";
import { Icon } from "./Icon";
import { cx } from "./ui";

export function SkipLink() {
  return <a href="#main" className="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-50 focus:rounded-input focus:bg-action focus:px-4 focus:py-2 focus:text-white">К содержимому</a>;
}

export function Wordmark({ section }: { section?: string }) {
  return (
    <span className="inline-flex items-center gap-2.5 font-bold tracking-tight">
      <span className="grid size-9 shrink-0 place-items-center rounded-input bg-highlight text-success-strong"><Icon name="tray" size={24} /></span>
      <span className="text-xl">Лоток</span>
      {section ? <span className="border-l border-line pl-2.5 text-sm font-medium text-muted">{section}</span> : null}
    </span>
  );
}

export function PageContainer({ className, ...props }: ComponentPropsWithoutRef<"main">) {
  return <main id="main" tabIndex={-1} {...props} className={cx("fp-container min-w-0 flex-1 outline-none", className)} />;
}

export function ContentGrid({ className, ...props }: ComponentPropsWithoutRef<"ul">) {
  return <ul {...props} className={cx("grid min-w-0 gap-4 md:gap-6", className)} />;
}

export function StickyActionBar({ children }: { children: ReactNode }) {
  return <div className="fp-mobile-action grid gap-2">{children}</div>;
}

export function DataTable({ label, headings, children, className }: {
  label: string; headings: ReactNode[]; children: ReactNode; className?: string;
}) {
  return (
    <div role="region" aria-label={label} tabIndex={0} className="min-w-0 max-w-full overflow-x-auto rounded-card border border-line bg-white">
      <table className={cx("w-full border-collapse text-left text-sm [&_td]:px-4 [&_td]:py-3 [&_th]:px-4 [&_th]:py-3", className)}>
        <thead className="border-b border-line bg-secondary text-muted">
          <tr>{headings.map((heading, i) => <th key={i} scope="col" className="font-semibold">{heading}</th>)}</tr>
        </thead>
        <tbody className="divide-y divide-separator [&_tr:focus-within]:bg-secondary [&_tr:hover]:bg-secondary">{children}</tbody>
      </table>
    </div>
  );
}
