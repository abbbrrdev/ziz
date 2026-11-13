import { Reveal } from "./reveal";

const ICON = { fill: "none", stroke: "currentColor", strokeWidth: 1.5, strokeLinecap: "round" as const, strokeLinejoin: "round" as const };

const CASES = [
  {
    icon: (
      <svg height="22" viewBox="0 0 24 24" width="22" {...ICON}>
        <rect height="16" rx="2" width="20" x="2" y="4" />
        <path d="M9 8l6 4-6 4V8Z" />
      </svg>
    ),
    title: "Кино",
    desc: "Найдёт сеанс под твой город и компанию, покажет свободные места — остаётся только нажать «оплатить».",
    tag: "— без похода по сайтам кинотеатров",
  },
  {
    icon: (
      <svg height="22" viewBox="0 0 24 24" width="22" {...ICON}>
        <path d="M3 22V6c0-2.76 1.34-5 3-5M6 1v6M9 1v6M9 7c0 2.76-1.34 5-3 5v9M21 22V8.5C21 5.46 19.2 3 17 3s-4 2.46-4 5.5V22" />
        <path d="M13 13h8" />
      </svg>
    ),
    title: "Рестораны и брони",
    desc: "Напишет администратору в WhatsApp или сам позвонит — столик, время, пожелания. Подтверждает только с твоего «да».",
    tag: "— без звонков самому",
  },
  {
    icon: (
      <svg height="22" viewBox="0 0 24 24" width="22" {...ICON}>
        <path d="M9 18V5l12-2v13" />
        <circle cx="6" cy="18" r="3" />
        <circle cx="18" cy="16" r="3" />
      </svg>
    ),
    title: "Концерты и мероприятия",
    desc: "Концерты, театр, стендап, спорт, туры — находит и показывает варианты из афиши под твой запрос.",
    tag: "— вся афиша в одном чате",
  },
  {
    icon: (
      <svg height="22" viewBox="0 0 24 24" width="22" {...ICON}>
        <path d="M12 21s-7-4.35-9.5-8.5C.5 8.5 2.5 4 7 4c2 0 3.5 1 5 3 1.5-2 3-3 5-3 4.5 0 6.5 4.5 4.5 8.5C19 16.65 12 21 12 21Z" />
      </svg>
    ),
    title: "Мини-сайты и приглашения",
    desc: "Соберёт сайт-приглашение на свадьбу, той или день рождения со своим стилем, RSVP и QR-кодом за несколько сообщений.",
    tag: "— своя ссылка вместо сарафанного радио",
  },
];

export function Cases() {
  return (
    <section className="section" id="cases" style={{ paddingTop: 80 }}>
      <Reveal>
        <div className="section-tag">Применение</div>
        <h2 className="section-h2">
          Работает
          <br />
          везде
        </h2>
        <p className="section-p">Ziz понимает контекст запроса и ведёт себя соответственно — в чате, по телефону или на отдельной странице.</p>
      </Reveal>

      <div className="cases-grid">
        {CASES.map((c, i) => (
          <Reveal className="case-card" delay={(i % 3) + 1} key={c.title}>
            <div className="case-icon">{c.icon}</div>
            <div className="case-title">{c.title}</div>
            <div className="case-desc">{c.desc}</div>
            <div className="case-tag">{c.tag}</div>
          </Reveal>
        ))}
      </div>
    </section>
  );
}
