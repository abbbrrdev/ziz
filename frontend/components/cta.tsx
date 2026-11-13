import { PixelMark } from "./pixel-mark";
import { SendIcon } from "./icons";
import { Reveal } from "./reveal";

const telegramLink = "https://t.me/Act1on1Bot?start=landing";

export function Cta() {
  return (
    <section className="shell">
      <Reveal className="cta">
        <div className="cta__mark"><PixelMark size={30} /></div>
        <p className="eyebrow">самое простое начало</p>
        <h2>
          Просто напиши <em>«привет».</em>
        </h2>
        <a className="btn btn--telegram" href={telegramLink} rel="noreferrer" target="_blank">
          <SendIcon /> открыть Telegram
        </a>
        <small>сейчас в закрытом тесте · Казахстан</small>
      </Reveal>
    </section>
  );
}
