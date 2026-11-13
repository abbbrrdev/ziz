import type { CSSProperties } from "react";
import { CallTimer } from "./call-timer";
import { CheckIcon } from "./icons";
import { Reveal } from "./reveal";

const ICON = { fill: "none", stroke: "currentColor", strokeWidth: 1.5, strokeLinecap: "round" as const, strokeLinejoin: "round" as const };

function RestaurantIcon() {
  return (
    <svg height="18" viewBox="0 0 24 24" width="18" {...ICON}>
      <rect height="20" rx="1" width="18" x="3" y="2" />
      <path d="M9 22V12h6v10M9 6h1M9 10h1M14 6h1M14 10h1" />
    </svg>
  );
}
function TicketIconSmall() {
  return (
    <svg height="16" viewBox="0 0 24 24" width="16" {...ICON}>
      <rect height="16" rx="2" width="20" x="2" y="4" />
      <path d="M9 8l6 4-6 4V8Z" />
    </svg>
  );
}
function ToothIcon() {
  return (
    <svg height="16" viewBox="0 0 24 24" width="16" {...ICON}>
      <rect height="18" rx="2" width="18" x="3" y="3" />
      <path d="M9 9h6M9 12h6M9 15h4" />
    </svg>
  );
}
function EndCallIcon() {
  return (
    <svg height="16" viewBox="0 0 24 24" width="16" {...ICON}>
      <line x1="23" x2="1" y1="1" y2="23" />
      <path d="M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07A19.42 19.42 0 0 1 3.43 9.58 19.79 19.79 0 0 1 .36 1 2 2 0 0 1 2.34 0h3a2 2 0 0 1 2 1.72c.13.96.36 1.9.7 2.81a2 2 0 0 1-.45 2.11L6.32 7.91" />
    </svg>
  );
}
function MicIcon() {
  return (
    <svg height="16" viewBox="0 0 24 24" width="16" {...ICON}>
      <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z" />
      <path d="M19 10v2a7 7 0 0 1-14 0v-2M12 19v3M8 22h8" />
    </svg>
  );
}

const WAVE_BARS = [
  { d: "0.6s", s: "0.3" },
  { d: "0.8s", s: "0.9" },
  { d: "0.5s", s: "0.5" },
  { d: "0.9s", s: "1.0" },
  { d: "0.7s", s: "0.7" },
  { d: "0.6s", s: "0.95" },
  { d: "0.8s", s: "0.4" },
  { d: "0.5s", s: "0.75" },
  { d: "0.7s", s: "0.3" },
];

function CallMockup() {
  return (
    <div className="call-mockup">
      <div className="call-top">
        <div className="call-label">Активный звонок</div>
        <div className="call-live">
          <div className="live-dot" />
          Live
        </div>
      </div>
      <div className="call-rest">
        <div className="rest-avatar"><RestaurantIcon /></div>
        <div>
          <div className="rest-name">Паприка</div>
          <div className="rest-num">+7 701 *** **12</div>
        </div>
      </div>
      <div className="call-timer-display"><CallTimer /></div>
      <div className="transcript-box">
        <div className="transcript-tag">Транскрипт</div>
        <div className="transcript-line"><strong>Ziz:</strong> Здравствуйте, хочу забронировать столик на четверых…</div>
        <div className="transcript-line" style={{ marginTop: 6 }}><strong>Паприка:</strong> Конечно! У окна или в зале?</div>
      </div>
      <div className="waveform">
        {WAVE_BARS.map((bar, i) => (
          <div className="wave-bar" key={i} style={{ "--d": bar.d, "--s": bar.s } as CSSProperties} />
        ))}
      </div>
      <div className="call-btns">
        <div className="call-btn"><MicIcon /></div>
        <div className="call-btn is-end"><EndCallIcon /></div>
      </div>
    </div>
  );
}

function ChatMockup() {
  return (
    <div className="chat-mockup">
      <div className="chat-msg-user">Забронируй столик в «Паприке» сегодня в 19:00 на четверых</div>
      <div className="chat-msg-ai">
        <strong>Нашёл!</strong> Паприка, Кунаева 10. Звоню прямо сейчас…
      </div>
      <div className="chat-typing">
        <span />
        <span />
        <span />
      </div>
      <div className="chat-status">
        <div className="chat-status-dot" />
        Звонок в процессе · <CallTimer />
      </div>
    </div>
  );
}

function HistoryMockup() {
  return (
    <div className="history-mockup">
      <div className="history-header">История дел</div>
      <div className="history-item">
        <div className="history-icon"><RestaurantIcon /></div>
        <div style={{ flex: 1 }}>
          <div className="history-name">Паприка · 4 персоны</div>
          <div className="history-time">Сегодня, 19:00</div>
        </div>
        <div className="history-badge badge-done">Готово</div>
      </div>
      <div className="history-item">
        <div className="history-icon"><TicketIconSmall /></div>
        <div style={{ flex: 1 }}>
          <div className="history-name">Kino Plaza · 2 билета</div>
          <div className="history-time">Завтра, 20:30</div>
        </div>
        <div className="history-badge badge-soon">Скоро</div>
      </div>
      <div className="history-item">
        <div className="history-icon"><ToothIcon /></div>
        <div style={{ flex: 1 }}>
          <div className="history-name">Стоматология</div>
          <div className="history-time">Пт, 10:30</div>
        </div>
        <div className="history-badge badge-soon">Скоро</div>
      </div>
      <div className="history-tiles">
        <div className="history-tile">
          <div className="history-tile-num">12</div>
          <div className="history-tile-label">дел</div>
        </div>
        <div className="history-tile">
          <div className="history-tile-num">0</div>
          <div className="history-tile-label">отмен</div>
        </div>
      </div>
    </div>
  );
}

function FeatList({ items }: { items: string[] }) {
  return (
    <div className="feat-list">
      {items.map((text) => (
        <div className="feat-item" key={text}>
          <div className="feat-item-dot"><CheckIcon className="feat-item-dot__icon" /></div>
          {text}
        </div>
      ))}
    </div>
  );
}

export function Features() {
  return (
    <section className="section" id="features" style={{ paddingTop: 0 }}>
      <Reveal>
        <div className="section-tag">Возможности</div>
        <h2 className="section-h2">
          Всё что нужно,
          <br />
          чтобы не звонить самому
        </h2>
      </Reveal>

      <Reveal className="feat-row feat-row--first">
        <div className="feat-visual" style={{ alignItems: "center", justifyContent: "center" }}>
          <CallMockup />
        </div>
        <div className="feat-text-col">
          <div className="section-tag">Голос</div>
          <h3>
            Звучит как человек.
            <br />
            Не как робот.
          </h3>
          <p>
            Ziz ведёт живой разговор — слышит ответ, уточняет детали, реагирует на вопросы. Сам проходит голосовое меню
            колл-центра и ждёт в очереди вместо тебя.
          </p>
          <FeatList
            items={[
              "Естественные паузы и интонации",
              "Отвечает на уточняющие вопросы",
              "Казахский и русский языки",
              "Переспрашивает, если не понял ответ",
            ]}
          />
        </div>
      </Reveal>

      <Reveal className="feat-row">
        <div className="feat-text-col is-reverse">
          <div className="section-tag">Интерфейс</div>
          <h3>
            Просто пиши.
            <br />
            Как другу.
          </h3>
          <p>
            Никаких форм и приложений. Пиши обычными словами в Telegram или WhatsApp — Ziz поймёт и сделает всё
            остальное сам.
          </p>
          <FeatList
            items={[
              "Работает через Telegram и WhatsApp",
              "Понимает неточные формулировки",
              "Уточняет детали, если нужно",
              "Отчёт сразу после звонка",
            ]}
          />
        </div>
        <div className="feat-visual is-reverse" style={{ alignItems: "center", justifyContent: "center" }}>
          <ChatMockup />
        </div>
      </Reveal>

      <Reveal className="feat-row">
        <div className="feat-visual" style={{ alignItems: "center", justifyContent: "center" }}>
          <HistoryMockup />
        </div>
        <div className="feat-text-col">
          <div className="section-tag">Память</div>
          <h3>
            Помнит всё
            <br />
            вместо тебя.
          </h3>
          <p>
            Вся история дел, напоминания о предстоящих визитах и отмена одним сообщением — всё в одном месте, без
            лишних приложений.
          </p>
          <FeatList
            items={[
              "Напомнит заранее о визите",
              "Отменит бронь по твоей просьбе",
              "Запомнит любимые места",
              "Покажет историю того, что сделал",
            ]}
          />
        </div>
      </Reveal>
    </section>
  );
}
