import { t, type Language, type TranslationKey } from '@/i18n';

const localeTag: Record<Language, string> = { ru: 'ru-RU', kk: 'kk-KZ', en: 'en-US' };
const weekdayKeys: TranslationKey[] = [
  'format.weekday.0', 'format.weekday.1', 'format.weekday.2', 'format.weekday.3', 'format.weekday.4', 'format.weekday.5', 'format.weekday.6',
];

function sameDay(a: Date, b: Date) {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
}

const hm = (d: Date) => `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;

// Chat list stamp: 09:41 · Вчера · Вт · 12.10.26
export function listStamp(iso: string, lang: Language, now = new Date()) {
  const d = new Date(iso);
  if (sameDay(d, now)) return hm(d);
  const y = new Date(now);
  y.setDate(now.getDate() - 1);
  if (sameDay(d, y)) return t(lang, 'format.yesterday');
  const diff = (now.getTime() - d.getTime()) / 86_400_000;
  if (diff < 7) return t(lang, weekdayKeys[d.getDay()]);
  return d.toLocaleDateString(localeTag[lang], { day: '2-digit', month: '2-digit', year: '2-digit' });
}

// Divider inside a chat: Сегодня 09:02 · Вчера 21:40 · 12 октября 18:00
export function dayStamp(iso: string, lang: Language, now = new Date()) {
  const d = new Date(iso);
  if (sameDay(d, now)) return `${t(lang, 'format.today')} ${hm(d)}`;
  const y = new Date(now);
  y.setDate(now.getDate() - 1);
  if (sameDay(d, y)) return `${t(lang, 'format.yesterday')} ${hm(d)}`;
  return `${d.toLocaleDateString(localeTag[lang], { day: 'numeric', month: 'long' })} ${hm(d)}`;
}

export function duration(seconds: number) {
  const m = Math.floor(seconds / 60);
  const s = Math.floor(seconds % 60);
  return `${m}:${String(s).padStart(2, '0')}`;
}

export function plural(n: number, one: string, few: string, many: string) {
  const n10 = n % 10;
  const n100 = n % 100;
  if (n10 === 1 && n100 !== 11) return one;
  if (n10 >= 2 && n10 <= 4 && (n100 < 12 || n100 > 14)) return few;
  return many;
}
