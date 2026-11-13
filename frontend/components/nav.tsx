"use client";

import { useEffect, useState } from "react";
import { PixelMark } from "./pixel-mark";
import { ArrowRightIcon } from "./icons";

const telegramLink = "https://t.me/Act1on1Bot?start=landing";

export function Nav() {
  const [scrolled, setScrolled] = useState(false);

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 50);
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);

  return (
    <nav className={`site-nav${scrolled ? " is-scrolled" : ""}`}>
      <a aria-label="Ziz — главная" className="logo-wrapper" href="#top">
        <span className="logo-mark"><PixelMark size={28} /></span>
        <span className="logo-text">ziz</span>
      </a>

      <ul className="nav-links">
        <li><a href="#how">Как работает</a></li>
        <li><a href="#cases">Применение</a></li>
        <li><a href="#features">Возможности</a></li>
      </ul>

      <div className="nav-right">
        <a className="btn-nav-cta" href={telegramLink} rel="noreferrer" target="_blank">
          Написать Ziz
          <ArrowRightIcon />
        </a>
      </div>
    </nav>
  );
}
