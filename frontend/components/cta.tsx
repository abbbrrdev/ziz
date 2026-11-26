"use client";

import Link from "next/link";
import { useI18n } from "../lib/i18n";
import { PRIVACY_PATH, TELEGRAM_LINK } from "../lib/links";
import { ArrowRightIcon } from "./icons";
import { Reveal } from "./reveal";

export function Cta() {
  const { t } = useI18n();

  return (
    <div className="cta-section">
      <Reveal className="cta-inner">
        <div className="cta-tag">{t.cta.tag}</div>
        <h2>{t.cta.heading}</h2>
        <p>{t.cta.sub}</p>
        <a className="btn-cta-dark" href={TELEGRAM_LINK} rel="noreferrer" target="_blank">
          {t.cta.button}
          <ArrowRightIcon />
        </a>
        <div className="cta-note">{t.cta.note}</div>
        <div className="cta-privacy-note">
          {t.cta.privacyPrefix} <Link href={PRIVACY_PATH}>{t.cta.privacyLinkText}</Link>
        </div>
      </Reveal>
    </div>
  );
}
