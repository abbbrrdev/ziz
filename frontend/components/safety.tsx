import { CheckIcon, LockIcon } from "./icons";
import { Reveal } from "./reveal";

const POINTS = [
  "Деньги и данные карты никогда не проходят через Ziz — платишь сам, по ссылке, Kaspi или Apple Pay.",
  "Перед письмом, звонком, бронью или оплатой Ziz всегда спрашивает явное «да». Без него — ничего не отправит.",
  "Капчу, SMS-код и пароль вводишь только ты — в настоящем окне у себя на экране.",
];

export function Safety() {
  return (
    <section className="shell" id="safety">
      <div className="safety">
        <Reveal className="safety__intro">
          <p className="eyebrow eyebrow--light"><LockIcon /> честные границы</p>
          <h2>Личные дела требуют доверия.</h2>
          <p>Поэтому у Ziz очень простые правила — без мелкого шрифта.</p>
        </Reveal>
        <ul className="safety__list">
          {POINTS.map((text, i) => (
            <Reveal as="li" className="safety__item" delay={(i % 3) + 1} key={text}>
              <CheckIcon className="safety__icon" />
              <p>{text}</p>
            </Reveal>
          ))}
        </ul>
      </div>
    </section>
  );
}
