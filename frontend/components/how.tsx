import { CheckIcon, ChatIcon, PhoneRingIcon } from "./icons";
import { Reveal } from "./reveal";

const STEPS = [
  {
    icon: <ChatIcon />,
    title: "Скажи, как есть",
    text: "«Найди маме хорошего врача на завтра» — этого уже достаточно, никакой формы и настроек.",
  },
  {
    icon: <PhoneRingIcon />,
    title: "Ziz берёт рутину",
    text: "Ищет, пишет и звонит, пока ты занят своими делами — и не теряет задачу через два дня.",
  },
  {
    icon: <CheckIcon />,
    title: "Ты говоришь «да»",
    text: "Письма, брони, звонки и оплата — только после твоего явного подтверждения. Никаких сюрпризов.",
  },
];

export function How() {
  return (
    <section className="section" id="how">
      <Reveal>
        <div className="section-tag">Как работает</div>
        <h2 className="section-h2">
          Три шага
          <br />
          до готового дела
        </h2>
        <p className="section-p">Никаких долгих форм и настроек. Просто напиши, что нужно, — как обычное сообщение другу.</p>
      </Reveal>

      <div className="steps-grid">
        {STEPS.map((step, i) => (
          <Reveal as="article" className="step-card" delay={(i % 3) + 1} key={step.title}>
            <span className="step-num">{String(i + 1).padStart(2, "0")}</span>
            <div className="step-icon">{step.icon}</div>
            <div className="step-title">{step.title}</div>
            <div className="step-desc">{step.text}</div>
          </Reveal>
        ))}
      </div>
    </section>
  );
}
