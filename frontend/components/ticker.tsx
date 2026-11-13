const ITEMS = ["Рестораны", "Кино", "Концерты", "Стендап", "Барбершопы", "СПА и массаж", "Клиники", "Спорт"];

const ICON = { fill: "none", stroke: "currentColor", strokeWidth: 1.5, strokeLinecap: "round" as const, strokeLinejoin: "round" as const };

function TickerDot() {
  return (
    <svg aria-hidden="true" height="6" viewBox="0 0 24 24" width="6" {...ICON} fill="currentColor" stroke="none">
      <circle cx="12" cy="12" r="12" />
    </svg>
  );
}

export function Ticker() {
  // Rendered twice back-to-back so the 28s CSS loop (-50% translate) is seamless.
  const row = (keyPrefix: string) => (
    <>
      {ITEMS.map((label) => (
        <div className="ticker-item" key={keyPrefix + label}>
          <TickerDot />
          <span>{label}</span>
        </div>
      ))}
    </>
  );

  return (
    <div className="ticker">
      <div className="ticker-track">
        {row("a-")}
        {row("b-")}
      </div>
    </div>
  );
}
