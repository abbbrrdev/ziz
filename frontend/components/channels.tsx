"use client";

import { useI18n } from "../lib/i18n";
import { BubblesIcon, ChatIcon, DesktopIcon, DeviceMobileIcon, SendIcon, WindowGridIcon } from "./icons";
import { Reveal } from "./reveal";

const ICONS = [
  <SendIcon key="telegram" />,
  <ChatIcon key="whatsapp" />,
  <BubblesIcon key="imessage" />,
  <DeviceMobileIcon key="app" />,
  <DesktopIcon key="mac" />,
  <WindowGridIcon key="windows" />,
];

export function Channels() {
  const { t } = useI18n();

  return (
    <section className="section" id="channels">
      <Reveal>
        <div className="section-tag">{t.channels.tag}</div>
        <h2 className="section-h2">
          {t.channels.heading[0]}
          <br />
          {t.channels.heading[1]}
        </h2>
        <p className="section-p">{t.channels.sub}</p>
      </Reveal>

      <div className="cases-grid channels-grid">
        {t.channels.items.map((item, i) => (
          <Reveal className="case-card" delay={(i % 3) + 1} key={item.label}>
            <div className="case-icon">{ICONS[i]}</div>
            <div className="case-title">{item.label}</div>
            <div className="case-did">{item.note}</div>
          </Reveal>
        ))}
      </div>
    </section>
  );
}
