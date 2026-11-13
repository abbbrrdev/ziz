"use client";

import { useEffect, useState } from "react";

/** Ticking call-duration readout for the voice-feature mockup, starting mid-call like the source. */
export function CallTimer() {
  const [seconds, setSeconds] = useState(47);

  useEffect(() => {
    const id = setInterval(() => setSeconds((s) => s + 1), 1000);
    return () => clearInterval(id);
  }, []);

  const m = String(Math.floor(seconds / 60)).padStart(2, "0");
  const s = String(seconds % 60).padStart(2, "0");
  return <>{m}:{s}</>;
}
