// Minimal i18n layer: English is the source language, Chinese (zh-CN) is a
// dictionary keyed by the English text. Components import `t()` and wrap
// user-visible strings; unknown strings fall back to English. The provider
// re-mounts its children when the language changes (cheap, rare action).
import { createContext, Fragment, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { zhCN } from "@/i18n/zh-CN";

export type Lang = "en" | "zh";

export const LANGS: { code: Lang; label: string }[] = [
  { code: "en", label: "English" },
  { code: "zh", label: "中文" },
];

const STORAGE_KEY = "ixpm-lang";
let current: Lang = detect();

function detect(): Lang {
  try {
    const stored = localStorage.getItem(STORAGE_KEY);
    if (stored === "en" || stored === "zh") return stored;
  } catch {
    /* ignore */
  }
  return typeof navigator !== "undefined" && navigator.language && navigator.language.toLowerCase().startsWith("zh") ? "zh" : "en";
}

export function getLang(): Lang {
  return current;
}

/** Switches the UI language and persists it. */
export function setLang(lang: Lang) {
  current = lang;
  try {
    localStorage.setItem(STORAGE_KEY, lang);
  } catch {
    /* ignore */
  }
  document.documentElement.lang = lang === "zh" ? "zh-CN" : "en";
}

/** translate looks the English text up in the active dictionary. */
export function translate(lang: Lang, text: string, vars?: Record<string, string | number>): string {
  let out = text;
  if (lang === "zh") {
    out = zhCN[text] ?? text;
  }
  if (vars) {
    for (const [k, v] of Object.entries(vars)) out = out.split(`{${k}}`).join(String(v));
  }
  return out;
}

/** t translates a UI string in the current language. */
export function t(text: string, vars?: Record<string, string | number>): string {
  return translate(current, text, vars);
}

const LangContext = createContext<{ lang: Lang; set: (l: Lang) => void }>({ lang: current, set: () => {} });

/** useLang returns the active language and a setter. */
export function useLang(): [Lang, (l: Lang) => void] {
  const { lang, set } = useContext(LangContext);
  return [lang, set];
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [lang, setState] = useState<Lang>(current);
  const set = (l: Lang) => {
    setLang(l);
    setState(l);
  };
  useEffect(() => {
    document.documentElement.lang = lang === "zh" ? "zh-CN" : "en";
  }, [lang]);
  return (
    <LangContext.Provider value={{ lang, set }}>
      <Fragment key={lang}>{children}</Fragment>
    </LangContext.Provider>
  );
}
