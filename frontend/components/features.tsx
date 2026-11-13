import { CalendarIcon, CursorIcon, MailIcon, PhoneRingIcon } from "./icons";
import { Reveal } from "./reveal";

type Feature = {
  title: string;
  text: string;
  anim: React.ReactNode;
};

function StatusAnim() {
  return (
    <div className="anim anim--status" aria-hidden="true">
      <span className="anim-status__row"><i /> написал ресторану</span>
      <span className="anim-status__row"><i /> ждём ответ</span>
      <span className="anim-status__row"><i /> подтверждено</span>
    </div>
  );
}

function HoldAnim() {
  return (
    <div className="anim anim--hold" aria-hidden="true">
      <span className="anim-hold__ring" /><span className="anim-hold__ring" /><span className="anim-hold__ring" />
      <PhoneRingIcon className="anim-hold__icon" />
    </div>
  );
}

function SeatsAnim() {
  return (
    <div className="anim anim--seats" aria-hidden="true">
      {Array.from({ length: 8 }).map((_, i) => (
        <span className={`anim-seat${i === 2 || i === 3 ? " is-picked" : ""}`} key={i} style={{ animationDelay: `${i * 0.12}s` }} />
      ))}
    </div>
  );
}

function PollAnim() {
  return (
    <div className="anim anim--poll" aria-hidden="true">
      <span className="anim-poll__bar" style={{ animationDelay: "0s" }} />
      <span className="anim-poll__bar" style={{ animationDelay: "0.25s" }} />
      <span className="anim-poll__bar" style={{ animationDelay: "0.5s" }} />
    </div>
  );
}

function MailCalendarAnim() {
  return (
    <div className="anim anim--mailcal" aria-hidden="true">
      <MailIcon className="anim-mailcal__icon anim-mailcal__icon--mail" />
      <CalendarIcon className="anim-mailcal__icon anim-mailcal__icon--cal" />
    </div>
  );
}

function CursorAnim() {
  return (
    <div className="anim anim--cursor" aria-hidden="true">
      <span className="anim-cursor__target" />
      <CursorIcon className="anim-cursor__pointer" />
    </div>
  );
}

const FEATURES: Feature[] = [
  {
    title: "Бронь и звонок за тебя",
    text: "Пишет администратору в WhatsApp или звонит сам — столик, запись, узнать по телефону. Детали — только с твоего «да».",
    anim: <StatusAnim />,
  },
  {
    title: "Повиси на линии за тебя",
    text: "Сам проходит голосовое меню колл-центра, молча ждёт в очереди и звонит тебе, когда ответит живой оператор.",
    anim: <HoldAnim />,
  },
  {
    title: "Кино без лишних кликов",
    text: "Находит сеанс под твой город и компанию, показывает места — ты нажимаешь «оплатить» и всё.",
    anim: <SeatsAnim />,
  },
  {
    title: "Общие дела с друзьями",
    text: "В групповом чате сам заводит опрос «куда идём» и считает, как поделить счёт — в остальную переписку не лезет.",
    anim: <PollAnim />,
  },
  {
    title: "Почта и календарь",
    text: "Показывает только важные письма, сам предлагает время и ставит встречу в календарь с напоминанием «пора выезжать».",
    anim: <MailCalendarAnim />,
  },
  {
    title: "Рядом за компьютером",
    text: "Позовёшь — увидит экран и покажет стрелкой, куда нажать. Отпустишь — забудет, что видел.",
    anim: <CursorAnim />,
  },
];

export function Features() {
  return (
    <section className="shell" id="features">
      <Reveal className="section-head">
        <p className="eyebrow">что умеет</p>
        <h2>Не чат-бот с ответами. Руки, которые делают дела.</h2>
        <p>Шесть вещей, которые Ziz берёт на себя уже сегодня — без новых приложений, прямо в переписке.</p>
      </Reveal>
      <div className="features-grid">
        {FEATURES.map((f, i) => (
          <Reveal className="feature-card" delay={(i % 3) + 1} key={f.title}>
            <div className="feature-card__anim-wrap">{f.anim}</div>
            <h3>{f.title}</h3>
            <p>{f.text}</p>
          </Reveal>
        ))}
      </div>
    </section>
  );
}
