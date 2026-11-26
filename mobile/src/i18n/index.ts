import * as Localization from 'expo-localization';

import { useSettings } from '@/store/settings';

import { en, kk, ru, type TranslationKey } from './translations';

export type Language = 'ru' | 'kk' | 'en';

const dictionaries: Record<Language, Record<TranslationKey, string>> = { ru, kk, en };

// Mirrors server/internal/i18n.DetectLang's device-locale analogue: pick the
// first system locale that's one of our three languages, default to "ru".
function systemLanguage(): Language {
  for (const locale of Localization.getLocales()) {
    const code = locale.languageCode?.toLowerCase();
    if (code === 'kk' || code === 'en' || code === 'ru') return code;
  }
  return 'ru';
}

// Substitutes "{}" placeholders in order — the TS equivalent of the
// server's fmt.Sprintf-based i18n.T, without a format-verb grammar since
// every mobile string takes plain strings or numbers.
export function t(lang: Language, key: TranslationKey, ...args: (string | number)[]): string {
  const template = dictionaries[lang][key];
  let i = 0;
  return template.replace(/\{\}/g, () => String(args[i++] ?? ''));
}

// Vote counts are the only plural-sensitive mobile string; kk takes one form
// for any n (Kazakh nouns don't inflect by count — see
// server/internal/i18n.pluralForm), ru needs one/few/many.
export function pluralVotes(lang: Language, n: number): string {
  if (lang === 'en') return n === 1 ? t(lang, 'message.vote_one', n) : t(lang, 'message.vote_few', n);
  if (lang === 'kk') return t(lang, 'message.vote_many', n);
  const mod10 = n % 10;
  const mod100 = n % 100;
  if (mod10 === 1 && mod100 !== 11) return t(lang, 'message.vote_one', n);
  if (mod10 >= 2 && mod10 <= 4 && !(mod100 >= 12 && mod100 <= 14)) return t(lang, 'message.vote_few', n);
  return t(lang, 'message.vote_many', n);
}

// useLanguage resolves the effective language: an explicit choice in
// Settings, or the phone's system locale when set to "system" (default).
export function useLanguage(): Language {
  const setting = useSettings((s) => s.language);
  return setting === 'system' ? systemLanguage() : setting;
}

// currentLanguage is useLanguage's non-hook twin, for the few call sites
// outside a component's render (src/api/http.ts's request(), mock.ts) that
// still need the resolved language.
export function currentLanguage(): Language {
  const setting = useSettings.getState().language;
  return setting === 'system' ? systemLanguage() : setting;
}

// useT gives screens a translator bound to the resolved language, e.g.
// `const t = useT(); t('settings.title')`.
export function useT() {
  const lang = useLanguage();
  return (key: TranslationKey, ...args: (string | number)[]) => t(lang, key, ...args);
}

export type { TranslationKey };
