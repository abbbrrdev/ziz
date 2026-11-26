import type { Metadata } from "next";
import localFont from "next/font/local";
import { GeistSans } from "geist/font/sans";
import { GeistMono } from "geist/font/mono";
import "./globals.css";
import { I18nProvider } from "../lib/i18n";

// Self-hosted (no runtime/build-time network calls): GeistSans/GeistMono ship
// as local font files inside the `geist` package (SIL OFL); Instrument Serif
// is vendored the same way the previous Manrope/Inter pair was — a single
// one-time download from the google/fonts OFL repo, committed here, see
// app/fonts/InstrumentSerif-OFL.txt.
const serif = localFont({
  src: [
    { path: "./fonts/InstrumentSerif-Regular.ttf", weight: "400", style: "normal" },
    { path: "./fonts/InstrumentSerif-Italic.ttf", weight: "400", style: "italic" },
  ],
  variable: "--font-serif-raw",
  display: "swap",
  // Instrument Serif has no Cyrillic glyphs. Next's automatic fallback face
  // otherwise sits in front of globals.css's own ", serif" fallback and
  // quietly renders Cyrillic in Arial metrics instead of falling through to
  // a real serif — disable it so Cyrillic text reaches our fallback.
  adjustFontFallback: false,
});

export const metadata: Metadata = {
  title: "Ziz — ИИ-друг, который бронирует и звонит за тебя",
  description:
    "Ziz пишет первым, бронирует столики и билеты, висит на линии колл-центра за тебя и помнит важное — прямо в Telegram и WhatsApp.",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html className={`${GeistSans.variable} ${GeistMono.variable} ${serif.variable}`} lang="ru">
      <body>
        <I18nProvider>{children}</I18nProvider>
      </body>
    </html>
  );
}
