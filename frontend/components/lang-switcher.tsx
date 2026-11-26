"use client";

import { LANG_LABELS, useI18n, type Lang } from "../lib/i18n";

const LANGS: Lang[] = ["ru", "kk", "en"];

export function LangSwitcher({ className = "" }: { className?: string }) {
  const { lang, setLang } = useI18n();

  return (
    <div className={`lang-switch ${className}`} role="group" aria-label="Language">
      {LANGS.map((code) => (
        <button
          className={code === lang ? "is-active" : ""}
          key={code}
          onClick={() => setLang(code)}
          type="button"
        >
          {LANG_LABELS[code]}
        </button>
      ))}
    </div>
  );
}
