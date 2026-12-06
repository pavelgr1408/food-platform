import { useEffect, useId, useRef, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { IconButton } from "./ui";

const FOCUSABLE = 'a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';

export function Modal({ title, onClose, children, hero, footer }: {
  title: string; onClose: () => void; children: ReactNode; hero?: ReactNode; footer?: ReactNode;
}) {
  const titleId = useId();
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(onClose);
  close.current = onClose;

  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null;
    const el = ref.current;
    el?.focus();
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";

    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") { close.current(); return; }
      if (e.key !== "Tab" || !el) return;
      const items = [...el.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(
        (item) => item.tabIndex >= 0 && !item.closest('[hidden], [inert], [aria-hidden="true"]'),
      );
      const first = items[0], last = items[items.length - 1];
      if (!first || !last) { e.preventDefault(); return; }
      const focused = document.activeElement;
      if (!el.contains(focused) || focused === el || (e.shiftKey ? focused === first : focused === last)) {
        e.preventDefault();
        (e.shiftKey ? last : first).focus();
      }
    };
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = overflow;
      prev?.focus();
    };
  }, []);

  return createPortal(
    <div className="fixed inset-0 z-50 flex items-end justify-center bg-ink/55 md:items-center md:p-6" onClick={() => close.current()}>
      <div ref={ref} tabIndex={-1} role="dialog" aria-modal="true" aria-labelledby={titleId} onClick={(e) => e.stopPropagation()}
        className="fp-dialog relative flex max-h-[92dvh] w-full max-w-lg flex-col overflow-hidden rounded-t-3xl bg-white shadow-lg outline-none md:rounded-3xl">
        <div className="min-h-0 overflow-y-auto overscroll-contain">
          {hero}
          <div className="p-5 md:p-6">
            <h2 id={titleId} className="mb-3 pr-10 text-[length:var(--lt-fs-h2)]">{title}</h2>
            {children}
          </div>
        </div>
        <IconButton label="Закрыть" icon="close" onClick={() => close.current()}
          className="absolute right-3 top-3 z-10 !bg-white !shadow-sm hover:!bg-secondary" />
        {footer ? <div className="border-t border-separator bg-white px-5 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))] md:px-6">{footer}</div> : null}
      </div>
    </div>,
    document.body,
  );
}
