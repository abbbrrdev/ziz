import { ChatDemo } from "./chat-demo";
import { ArrowDownIcon, ChatIcon, SendIcon } from "./icons";

const telegramLink = "https://t.me/Act1on1Bot?start=landing";
const whatsappLink = "https://wa.me/77077287356?text=" + encodeURIComponent("Привет, Ziz!");

export function Hero() {
  return (
    <section className="hero shell" id="top">
      <div className="hero__grid">
        <div>
          <p className="eyebrow">личный ии-помощник · telegram и whatsapp</p>
          <h1>
            Пишешь как другу.
            <br />
            Дела <em>двигаются</em> сами.
          </h1>
          <p className="hero__lead">
            Ziz бронирует столики, висит на линии за тебя в колл-центре, находит сеанс в кино и помнит, что вчера обещал.
            Прямо в мессенджере — без новых приложений и форм.
          </p>
          <div className="hero__actions">
            <a className="btn btn--telegram" href={telegramLink} rel="noreferrer" target="_blank">
              <SendIcon /> написать в Telegram
            </a>
            <a className="btn btn--whatsapp" href={whatsappLink} rel="noreferrer" target="_blank">
              <ChatIcon /> написать в WhatsApp
            </a>
          </div>
          <div className="hero__proof">
            <span><b>да</b> перед каждым действием</span>
            <span><b>карта</b> не проходит через Ziz</span>
          </div>
        </div>
        <ChatDemo />
      </div>
      <a className="hero__scroll" href="#features">
        смотреть, что умеет <ArrowDownIcon />
      </a>
    </section>
  );
}
