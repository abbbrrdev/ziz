"use client";

import { useEffect, useRef, useState } from "react";
import { CheckIcon } from "./icons";
import { PixelMark } from "./pixel-mark";
import { usePrefersReducedMotion } from "./use-reduced-motion";

// Delay (ms) spent AT phase[i] before moving to phase i+1. Index 8 is a
// blank gap so the demo visibly resets before looping from the top.
const PHASE_DELAYS = [650, 1100, 1300, 1700, 500, 1500, 1700, 3200, 900];

const STATUS_TEXT = ["", "Написал «Паприке» в WhatsApp", "Ждём ответ администратора", "Подтверждено — стол на 4, 19:00"];

export function ChatDemo() {
  const reducedMotion = usePrefersReducedMotion();
  const containerRef = useRef<HTMLDivElement>(null);
  const [inView, setInView] = useState(false);
  const [phase, setPhase] = useState(0);

  useEffect(() => {
    const el = containerRef.current;
    if (!el || typeof IntersectionObserver === "undefined") {
      setInView(true);
      return;
    }
    const observer = new IntersectionObserver(([entry]) => setInView(entry.isIntersecting), { threshold: 0.35 });
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    if (reducedMotion || !inView) return;
    const timer = setTimeout(() => setPhase((p) => (p + 1) % PHASE_DELAYS.length), PHASE_DELAYS[phase]);
    return () => clearTimeout(timer);
  }, [phase, inView, reducedMotion]);

  // A static, fully-told frame when motion is reduced — same story, no loop.
  const active = reducedMotion ? 7 : phase;
  const live = active >= 1 && active <= 7;
  const showTyping = active === 2;
  const showCard = active >= 3 && live;
  const buttonActive = active >= 4 && live;
  const statusStep = live ? (active >= 7 ? 3 : active >= 6 ? 2 : active >= 5 ? 1 : 0) : 0;

  return (
    <div ref={containerRef} aria-hidden="true" className="chat-demo">
      <div className="chat-demo__head">
        <span className="chat-demo__avatar"><PixelMark size={18} /></span>
        <div className="chat-demo__who"><strong>Ziz</strong><span>в сети</span></div>
      </div>
      <div className="chat-demo__body">
        <div className={`chat-demo__bubble chat-demo__bubble--user ${live ? "is-in" : ""}`}>
          Забронируй столик на 4 в пятницу, в 19:00
        </div>
        {showTyping && (
          <div className="chat-demo__typing"><span /><span /><span /></div>
        )}
        <div className={`chat-demo__card ${showCard ? "is-in" : ""}`}>
          <p className="chat-demo__card-title">Паприка · Кунаева 10</p>
          <p className="chat-demo__card-sub">Стол на 4 свободен в 19:00 и 21:00</p>
          <div className="chat-demo__card-actions">
            <span className={`chat-demo__chip ${buttonActive ? "is-active" : ""}`}>да, бронируй 19:00</span>
            <span className="chat-demo__chip chat-demo__chip--ghost">показать другие</span>
          </div>
        </div>
      </div>
      <div className={`chat-demo__status chat-demo__status--${statusStep} ${statusStep ? "is-in" : ""}`}>
        {statusStep > 0 && statusStep < 3 && <span className="chat-demo__spinner" />}
        {statusStep === 3 && <CheckIcon className="chat-demo__status-icon" />}
        <span>{STATUS_TEXT[statusStep]}</span>
      </div>
    </div>
  );
}
