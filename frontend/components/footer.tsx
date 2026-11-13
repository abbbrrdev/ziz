import { PixelMark } from "./pixel-mark";

export function Footer() {
  return (
    <footer className="footer shell">
      <a aria-label="Ziz — главная" className="nav__brand" href="#top">
        <span className="nav__mark"><PixelMark size={17} /></span>
        ziz
      </a>
      <p>Личный помощник для тех,<br />кто хочет освободить голову.</p>
      <nav aria-label="Ссылки футера">
        <a href="#features">возможности</a>
        <a href="#how">как работает</a>
        <a href="#safety">приватность</a>
      </nav>
      <small>© 2026 Ziz<br />Астана, Казахстан</small>
    </footer>
  );
}
