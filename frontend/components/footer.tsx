import { PixelMark } from "./pixel-mark";

const telegramLink = "https://t.me/Act1on1Bot?start=landing";
const whatsappLink = "https://wa.me/77077287356?text=" + encodeURIComponent("Привет, Ziz!");

export function Footer() {
  return (
    <footer className="site-footer">
      <div className="footer-top">
        <div className="footer-brand">
          <a aria-label="Ziz — главная" className="footer-brand-logo" href="#top">
            <span className="logo-mark-dark"><PixelMark size={24} /></span>
            <span className="logo-text-dark">ziz</span>
          </a>
          <p>Личный ИИ-друг, который пишет, звонит и помнит за тебя. Один запрос — и дело сделано.</p>
        </div>
        <div className="footer-cols">
          <div className="footer-col">
            <h4>Продукт</h4>
            <ul>
              <li><a href="#how">Как работает</a></li>
              <li><a href="#cases">Применение</a></li>
              <li><a href="#features">Возможности</a></li>
            </ul>
          </div>
          <div className="footer-col">
            <h4>Связь</h4>
            <ul>
              <li><a href={telegramLink} rel="noreferrer" target="_blank">Telegram</a></li>
              <li><a href={whatsappLink} rel="noreferrer" target="_blank">WhatsApp</a></li>
            </ul>
          </div>
        </div>
      </div>
      <div className="footer-bottom">
        <span>© 2026 Ziz. Все права защищены.</span>
        <span>Сделано в Казахстане</span>
      </div>
    </footer>
  );
}
