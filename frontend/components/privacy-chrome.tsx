"use client";

import Link from "next/link";
import type { ReactNode } from "react";
import { useI18n } from "../lib/i18n";
import { Footer } from "./footer";
import { Nav } from "./nav";

export function PrivacyChrome({ children }: { children: ReactNode }) {
  const { t } = useI18n();

  return (
    <main>
      <Nav />
      <div className="privacy-page">
        <div className="privacy-header">
          <Link className="privacy-back" href="/">{t.privacyPage.back}</Link>
          <div className="privacy-badge">{t.privacyPage.draftBadge}</div>
          <h1>{t.privacyPage.title}</h1>
          <p className="privacy-intro">{t.privacyPage.intro}</p>
          <p className="privacy-lang-note">{t.privacyPage.languageNote}</p>
        </div>

        <div className="privacy-body">{children}</div>
      </div>
      <Footer />
    </main>
  );
}
