import { PixelMark } from "./pixel-mark";
import { SendIcon } from "./icons";

const telegramLink = "https://t.me/Act1on1Bot?start=landing";

export function Nav() {
  return (
    <header className="nav shell">
      <a aria-label="Ziz — главная" className="nav__brand" href="#top">
        <span className="nav__mark"><PixelMark size={19} /></span>
        ziz
      </a>
      <nav aria-label="Навигация по разделам" className="nav__links">
        <a href="#features">возможности</a>
        <a href="#how">как это работает</a>
        <a href="#safety">безопасность</a>
        <a href="#faq">вопросы</a>
      </nav>
      <a className="btn btn--telegram" href={telegramLink} rel="noreferrer" target="_blank">
        <SendIcon /> написать Ziz
      </a>
    </header>
  );
}
