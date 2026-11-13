import { ArrowRightIcon } from "./icons";
import { Reveal } from "./reveal";

const telegramLink = "https://t.me/Act1on1Bot?start=landing";

export function Cta() {
  return (
    <div className="cta-section">
      <Reveal className="cta-inner">
        <div className="cta-tag">Начать</div>
        <h2>
          Готов начать?
        </h2>
        <p>Напиши «привет» — Ziz сам подскажет, с чего начать.</p>
        <a className="btn-cta-dark" href={telegramLink} rel="noreferrer" target="_blank">
          Написать в Telegram
          <ArrowRightIcon />
        </a>
        <div className="cta-note">сейчас закрытый бесплатный тест · Казахстан</div>
      </Reveal>
    </div>
  );
}
