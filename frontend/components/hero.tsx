"use client";

import { useI18n } from "../lib/i18n";
import { TELEGRAM_LINK } from "../lib/links";
import { ArrowRightIcon } from "./icons";
import { PixelMark } from "./pixel-mark";

function HeroPhone() {
  const { t } = useI18n();
  const c = t.hero.chat;

  return (
    <div className="hero-phone">
      <div className="hero-phone-head">
        <span className="hero-phone-avatar">
          <PixelMark size={18} />
        </span>
        <span className="hero-phone-name">{c.contactName}</span>
        <span className="hero-phone-online">{c.typingLabel}</span>
      </div>
      <div className="chat-mockup">
        <div className="chat-msg-user">{c.userMsg}</div>
        <div className="chat-msg-ai">{c.ziz1}</div>
        <div className="chat-status">
          <div className="chat-status-dot" />
          {c.statusLabel}
        </div>
        <div className="chat-msg-ai">{c.ziz2}</div>
      </div>
    </div>
  );
}

export function Hero() {
  const { t } = useI18n();

  return (
    <div className="hero" id="top">
      <div className="hero-bg" />
      <div className="hero-content hero-content--split">
        <div className="hero-text">
          <div className="hero-badge">
            <span className="badge-pill">{t.hero.badgePill}</span>
            {t.hero.badgeText}
          </div>

          <h1>
            {t.hero.heading[0]}
            <br />
            <span>{t.hero.heading[1]}</span>
          </h1>

          <p className="hero-sub">{t.hero.sub}</p>

          <div className="hero-actions">
            <a className="btn-primary" href={TELEGRAM_LINK} rel="noreferrer" target="_blank">
              {t.hero.ctaPrimary}
              <ArrowRightIcon />
            </a>
            <a className="btn-secondary" href="#how">
              {t.hero.ctaSecondary}
            </a>
          </div>
        </div>

        <div className="hero-visual">
          <HeroPhone />
        </div>
      </div>
    </div>
  );
}
