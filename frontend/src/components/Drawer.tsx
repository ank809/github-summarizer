"use client";

import { useEffect, useRef, type ReactNode } from "react";
import { CloseIcon } from "./Icons";

interface Props {
  title: string;
  subtitle?: string;
  actions?: ReactNode;
  onClose: () => void;
  children: ReactNode;
}

/** A right-hand panel for reading a note or a source file without leaving the chat. */
export function Drawer({ title, subtitle, actions, onClose, children }: Props) {
  const closeRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    closeRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
      previous?.focus?.();
    };
  }, [onClose]);

  return (
    <>
      <div className="scrim" onClick={onClose} aria-hidden />
      <aside className="drawer" role="dialog" aria-modal="true" aria-label={title}>
        <header className="drawer-head">
          <div className="drawer-titles">
            <h2 className="drawer-title">{title}</h2>
            {subtitle && <div className="drawer-path">{subtitle}</div>}
          </div>
          <div className="drawer-actions">
            {actions}
            <button ref={closeRef} type="button" className="icon-btn" onClick={onClose} aria-label="Close panel">
              <CloseIcon />
            </button>
          </div>
        </header>
        <div className="drawer-body">{children}</div>
      </aside>
    </>
  );
}
