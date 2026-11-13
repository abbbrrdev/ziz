import type { Metadata } from "next";
import localFont from "next/font/local";
import "./globals.css";

// Self-hosted (no runtime/build-time network calls): variable fonts from the
// google/fonts OFL repo, each a single file covering the whole weight range.
const display = localFont({
  src: "./fonts/Manrope-Variable.ttf",
  weight: "200 800",
  variable: "--font-display",
  display: "swap",
});

const body = localFont({
  src: "./fonts/Inter-Variable.ttf",
  weight: "100 900",
  variable: "--font-body",
  display: "swap",
});

export const metadata: Metadata = {
  title: "Ziz — свой человек в мессенджере",
  description:
    "Ziz пишет первым, бронирует столики, висит на линии за тебя и помнит важное — прямо в Telegram и WhatsApp.",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html className={`${display.variable} ${body.variable}`} lang="ru">
      <body>{children}</body>
    </html>
  );
}
