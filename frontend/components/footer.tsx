"use client";

import Link from "next/link";
import { useI18n } from "../lib/i18n";
import { PRIVACY_PATH, TELEGRAM_LINK, WHATSAPP_LINK } from "../lib/links";
import { LangSwitcher } from "./lang-switcher";
import { PixelMark } from "./pixel-mark";

export function Footer() {
  const { t } = useI18n();

  return (
    <footer className="site-footer">
      <div className="footer-top">
        <div className="footer-brand">
          <Link aria-label="Ziz — главная" className="footer-brand-logo" href="/">
            <span className="logo-mark-dark"><PixelMark size={24} /></span>
            <span className="logo-text-dark">ziz</span>
          </Link>
          <p>{t.footer.tagline}</p>
        </div>
        <div className="footer-cols">
          <div className="footer-col">
            <h4>{t.footer.productHeading}</h4>
            <ul>
              <li><Link href="/#how">{t.footer.links.how}</Link></li>
              <li><Link href="/#scenarios">{t.footer.links.scenarios}</Link></li>
              <li><Link href="/#features">{t.footer.links.features}</Link></li>
              <li><Link href="/#channels">{t.footer.links.channels}</Link></li>
            </ul>
          </div>
          <div className="footer-col">
            <h4>{t.footer.contactHeading}</h4>
            <ul>
              <li><a href={TELEGRAM_LINK} rel="noreferrer" target="_blank">Telegram</a></li>
              <li><a href={WHATSAPP_LINK} rel="noreferrer" target="_blank">WhatsApp</a></li>
              <li><Link href={PRIVACY_PATH}>{t.footer.privacy}</Link></li>
            </ul>
          </div>
        </div>
      </div>
      <div className="footer-bottom">
        <span>© 2026 Ziz. {t.footer.rights}</span>
        <LangSwitcher className="lang-switch--light" />
        <span>{t.footer.madeIn}</span>
      </div>
    </footer>
  );
}
