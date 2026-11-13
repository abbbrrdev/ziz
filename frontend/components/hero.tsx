"use client";

import { useEffect, useRef, useState } from "react";
import { ArrowRightIcon } from "./icons";

const telegramLink = "https://t.me/Act1on1Bot?start=landing";

export function Hero() {
  const videoRef = useRef<HTMLVideoElement>(null);
  const [loaded, setLoaded] = useState(false);

  // readyState can already be past HAVE_FUTURE_DATA by the time this effect
  // runs (the browser starts loading the SSR'd <video> before hydration
  // attaches a canplay handler), so the event alone can be missed; check the
  // state directly first and keep an 800ms fallback either way, same as the
  // source's vanilla-JS version.
  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    const onReady = () => setLoaded(true);
    if (video.readyState >= 3) {
      onReady();
      return;
    }
    video.addEventListener("canplay", onReady, { once: true });
    const fallback = setTimeout(onReady, 800);
    return () => {
      video.removeEventListener("canplay", onReady);
      clearTimeout(fallback);
    };
  }, []);

  return (
    <div className="hero" id="top">
      <div className="hero-video-wrap">
        <video
          autoPlay
          className={loaded ? "is-loaded" : ""}
          loop
          muted
          playsInline
          poster="/video/hero-poster.jpg"
          preload="metadata"
          ref={videoRef}
        >
          <source media="(max-width: 860px)" src="/video/hero-720.mp4" type="video/mp4" />
          <source src="/video/hero-1280.mp4" type="video/mp4" />
        </video>
      </div>
      <div className="hero-overlay" />

      <div className="hero-content">
        <div className="hero-badge">
          <span className="badge-pill">Тест</span>
          сейчас закрытый период · Казахстан
        </div>

        <h1>
          Напиши что нужно.
          <br />
          <span>Ziz</span> сделает.
        </h1>

        <p className="hero-sub">
          Забронирует столик, высидит на линии колл-центра, найдёт сеанс в кино — прямо в Telegram или WhatsApp. Ничего
          не отправляет и не платит без твоего явного «да».
        </p>

        <div className="hero-actions">
          <a className="btn-primary" href={telegramLink} rel="noreferrer" target="_blank">
            Написать в Telegram
            <ArrowRightIcon />
          </a>
          <a className="btn-secondary" href="#how">
            Как это работает
          </a>
        </div>
      </div>
    </div>
  );
}
