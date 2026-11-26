"use client";

import { useI18n } from "../lib/i18n";
import { BellIcon, DocumentIcon, ForkGlassIcon, MailIcon, PlaneIcon, TicketSmallIcon } from "./icons";
import { Reveal } from "./reveal";

const ICONS = [
  <TicketSmallIcon key="ticket" />,
  <ForkGlassIcon key="fork" />,
  <BellIcon key="bell" />,
  <MailIcon key="mail" />,
  <DocumentIcon key="doc" />,
  <PlaneIcon key="plane" />,
];

export function Scenarios() {
  const { t } = useI18n();

  return (
    <section className="section" id="scenarios">
      <Reveal>
        <div className="section-tag">{t.scenarios.tag}</div>
        <h2 className="section-h2">
          {t.scenarios.heading[0]}
          <br />
          {t.scenarios.heading[1]}
        </h2>
        <p className="section-p">{t.scenarios.sub}</p>
      </Reveal>

      <div className="cases-grid">
        {t.scenarios.items.map((item, i) => (
          <Reveal className="case-card" delay={(i % 3) + 1} key={item.title}>
            <div className="case-icon">{ICONS[i]}</div>
            <div className="case-title">{item.title}</div>
            <div className="case-msg">{item.msg}</div>
            <div className="case-did">{item.did}</div>
          </Reveal>
        ))}
      </div>
    </section>
  );
}
