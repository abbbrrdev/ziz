"use client";

import type { CSSProperties } from "react";
import { useI18n } from "../lib/i18n";
import { CallTimer } from "./call-timer";
import { ChatIcon, CheckIcon } from "./icons";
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
function ImageIcon() {
  return (
    <svg height="18" viewBox="0 0 24 24" width="18" {...ICON}>
      <rect height="18" rx="2" width="18" x="3" y="3" />
      <circle cx="9" cy="9" r="1.5" />
      <path d="m3 16 5-5 4 4 3-3 6 6" />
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
  const { t } = useI18n();
  const m = t.features.mock.call;
  return (
    <div className="call-mockup">
      <div className="call-top">
        <div className="call-label">{m.label}</div>
        <div className="call-live">
          <div className="live-dot" />
          {m.live}
        </div>
      </div>
      <div className="call-rest">
        <div className="rest-avatar"><RestaurantIcon /></div>
        <div>
          <div className="rest-name">{m.restName}</div>
          <div className="rest-num">{m.restNum}</div>
        </div>
      </div>
      <div className="call-timer-display"><CallTimer /></div>
      <div className="transcript-box">
        <div className="transcript-tag">{m.transcriptTag}</div>
        <div className="transcript-line"><strong>Ziz:</strong> {m.zizLine}</div>
        <div className="transcript-line" style={{ marginTop: 6 }}><strong>{m.restName}:</strong> {m.themLine}</div>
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

function ForwardMockup() {
  const { t } = useI18n();
  const m = t.features.mock.forward;
  return (
    <div className="chat-mockup">
      <div className="fwd-tag">{m.fwdTag}</div>
      <div className="chat-msg-user">{m.fwdText}</div>
      <div className="chat-msg-ai">
        <strong>{m.noteLabel}:</strong> {m.note}
      </div>
      <div className="mock-choice-btns">
        <span className="mock-btn mock-btn--primary">{m.yes}</span>
        <span className="mock-btn">{m.no}</span>
      </div>
    </div>
  );
}

function PhotoMockup() {
  const { t } = useI18n();
  const m = t.features.mock.photo;
  return (
    <div className="history-mockup">
      <div className="history-header">{m.tag}</div>
      <div className="history-item" style={{ marginBottom: 14 }}>
        <div className="history-icon"><ImageIcon /></div>
        <div style={{ flex: 1 }}>
          <div className="history-name">{m.result}</div>
          <div className="history-time">{m.detail}</div>
        </div>
      </div>
      <div className="mock-choice-btns">
        <span className="mock-btn mock-btn--primary">{m.action1}</span>
        <span className="mock-btn">{m.action2}</span>
      </div>
    </div>
  );
}

function HistoryMockup() {
  const { t } = useI18n();
  const m = t.features.mock.history;
  return (
    <div className="history-mockup">
      <div className="history-header">{m.header}</div>
      <div className="history-item">
        <div className="history-icon"><RestaurantIcon /></div>
        <div style={{ flex: 1 }}>
          <div className="history-name">{m.item1Name}</div>
          <div className="history-time">{m.item1Time}</div>
        </div>
        <div className="history-badge badge-done">{m.doneBadge}</div>
      </div>
      <div className="history-item">
        <div className="history-icon"><TicketIconSmall /></div>
        <div style={{ flex: 1 }}>
          <div className="history-name">{m.item2Name}</div>
          <div className="history-time">{m.item2Time}</div>
        </div>
        <div className="history-badge badge-soon">{m.soonBadge}</div>
      </div>
      <div className="history-item">
        <div className="history-icon"><ChatIcon /></div>
        <div style={{ flex: 1 }}>
          <div className="history-name">{m.item3Name}</div>
          <div className="history-time">{m.item3Time}</div>
        </div>
      </div>
      <div className="history-tiles">
        <div className="history-tile">
          <div className="history-tile-num">12</div>
          <div className="history-tile-label">{m.tile1Label}</div>
        </div>
        <div className="history-tile">
          <div className="history-tile-num">0</div>
          <div className="history-tile-label">{m.tile2Label}</div>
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

const VISUALS = [<CallMockup key="call" />, <ForwardMockup key="fwd" />, <PhotoMockup key="photo" />, <HistoryMockup key="history" />];

export function Features() {
  const { t } = useI18n();

  return (
    <section className="section" id="features" style={{ paddingTop: 0 }}>
      <Reveal>
        <div className="section-tag">{t.features.tag}</div>
        <h2 className="section-h2">
          {t.features.heading[0]}
          <br />
          {t.features.heading[1]}
        </h2>
      </Reveal>

      {t.features.rows.map((row, i) => {
        const reverse = i % 2 === 1;
        return (
          <Reveal className={`feat-row${i === 0 ? " feat-row--first" : ""}`} key={row.tag}>
            <div className={`feat-visual${reverse ? " is-reverse" : ""}`} style={{ alignItems: "center", justifyContent: "center" }}>
              {VISUALS[i]}
            </div>
            <div className={`feat-text-col${reverse ? " is-reverse" : ""}`}>
              <div className="section-tag">{row.tag}</div>
              <h3>
                {row.heading[0]}
                <br />
                {row.heading[1]}
              </h3>
              <p>{row.text}</p>
              <FeatList items={row.list} />
            </div>
          </Reveal>
        );
      })}
    </section>
  );
}
