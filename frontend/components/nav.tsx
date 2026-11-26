"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { useI18n } from "../lib/i18n";
import { TELEGRAM_LINK } from "../lib/links";
import { ArrowRightIcon } from "./icons";
import { LangSwitcher } from "./lang-switcher";
import { PixelMark } from "./pixel-mark";

export function Nav() {
  const { t } = useI18n();
  const [scrolled, setScrolled] = useState(false);

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 50);
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);

  return (
    <nav className={`site-nav${scrolled ? " is-scrolled" : ""}`}>
      <Link aria-label="Ziz — главная" className="logo-wrapper" href="/">
        <span className="logo-mark"><PixelMark size={28} /></span>
        <span className="logo-text">ziz</span>
      </Link>

      <ul className="nav-links">
        <li><Link href="/#how">{t.nav.how}</Link></li>
        <li><Link href="/#scenarios">{t.nav.scenarios}</Link></li>
        <li><Link href="/#features">{t.nav.features}</Link></li>
        <li><Link href="/#channels">{t.nav.channels}</Link></li>
      </ul>

      <div className="nav-right">
        <LangSwitcher />
        <a className="btn-nav-cta" href={TELEGRAM_LINK} rel="noreferrer" target="_blank">
          {t.nav.ctaButton}
          <ArrowRightIcon />
        </a>
      </div>
    </nav>
  );
}
