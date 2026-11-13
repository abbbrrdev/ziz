"use client";

import { createElement, useEffect, useRef, useState } from "react";

type RevealProps = {
  children: React.ReactNode;
  className?: string;
  /** 1–6: staggers the transition for grids/lists of cards (see .reveal--N in globals.css). */
  delay?: number;
  /** HTML tag to render — "li" keeps list semantics valid inside <ol>/<ul>. */
  as?: "div" | "li" | "article";
};

/** Fades a section/card in once it scrolls into view; stays visible afterwards. */
export function Reveal({ children, className = "", delay, as = "div" }: RevealProps) {
  const ref = useRef<HTMLElement | null>(null);
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (typeof IntersectionObserver === "undefined") {
      setVisible(true);
      return;
    }
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry.isIntersecting) {
          setVisible(true);
          observer.disconnect();
        }
      },
      { threshold: 0.2 },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const delayClass = delay ? ` reveal--${delay}` : "";
  return createElement(
    as,
    { ref, className: `reveal${delayClass} ${visible ? "is-visible" : ""} ${className}` },
    children,
  );
}
