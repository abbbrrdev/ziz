import { Reveal } from "./reveal";

const STEPS = [
  {
    title: "Скажи, как есть",
    text: "«Найди маме хорошего врача на завтра» — этого уже достаточно, никакой формы и настроек.",
  },
  {
    title: "Ziz берёт рутину",
    text: "Ищет, сравнивает, пишет и звонит, пока ты занят своими делами — и не теряет задачу через два дня.",
  },
  {
    title: "Ты говоришь «да»",
    text: "Письма, брони, звонки и оплата — только после твоего явного подтверждения. Никаких сюрпризов.",
  },
];

export function How() {
  return (
    <section className="shell" id="how">
      <Reveal className="section-head">
        <p className="eyebrow">как это работает</p>
        <h2>Без онбординга. С первого нормального сообщения.</h2>
      </Reveal>
      <ol className="how-list">
        {STEPS.map((s, i) => (
          <Reveal as="li" className="how-step" delay={(i % 3) + 1} key={s.title}>
            <span className="how-step__num">{String(i + 1).padStart(2, "0")}</span>
            <h3>{s.title}</h3>
            <p>{s.text}</p>
          </Reveal>
        ))}
      </ol>
    </section>
  );
}
