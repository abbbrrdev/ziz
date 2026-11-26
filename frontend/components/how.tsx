"use client";

import { useI18n } from "../lib/i18n";
import { CheckIcon, ChatIcon, PhoneRingIcon } from "./icons";
import { Reveal } from "./reveal";

const STEP_ICONS = [<ChatIcon key="chat" />, <PhoneRingIcon key="phone" />, <CheckIcon key="check" />];

export function How() {
  const { t } = useI18n();

  return (
    <section className="section" id="how">
      <Reveal>
        <div className="section-tag">{t.how.tag}</div>
        <h2 className="section-h2">
          {t.how.heading[0]}
          <br />
          {t.how.heading[1]}
        </h2>
        <p className="section-p">{t.how.sub}</p>
      </Reveal>

      <div className="steps-grid">
        {t.how.steps.map((step, i) => (
          <Reveal as="article" className="step-card" delay={(i % 3) + 1} key={step.title}>
            <span className="step-num">{String(i + 1).padStart(2, "0")}</span>
            <div className="step-icon">{STEP_ICONS[i]}</div>
            <div className="step-title">{step.title}</div>
            <div className="step-desc">{step.text}</div>
          </Reveal>
        ))}
      </div>
    </section>
  );
}
