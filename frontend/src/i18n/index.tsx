import { createContext, type ReactNode, useCallback, useContext, useMemo, useState } from "react";
import { de } from "./de";
import { en, type Messages } from "./en";

export const locales = ["de", "en"] as const;
export type Locale = (typeof locales)[number];

const catalogs: Record<Locale, Messages> = { de, en };
const storageKey = "bf-locale";

type Leaves<T, Prefix extends string = ""> = {
  [K in keyof T & string]: T[K] extends string ? `${Prefix}${K}` : Leaves<T[K], `${Prefix}${K}.`>;
}[keyof T & string];

type Leaf = Leaves<Messages>;
type PluralBase<K> = K extends `${infer Base}_one` ? Base : never;

/** A message key; plural messages are addressed without their _one/_other suffix. */
export type MessageKey = Leaf | PluralBase<Leaf>;
export type Vars = Record<string, string | number>;

export function isLocale(value: unknown): value is Locale {
  return typeof value === "string" && (locales as readonly string[]).includes(value);
}

/** The stored choice, else the first browser language we have, else English. */
export function detectLocale(): Locale {
  const stored = localStorage.getItem(storageKey);
  if (isLocale(stored)) return stored;
  for (const language of navigator.languages ?? [navigator.language]) {
    const base = language.slice(0, 2).toLowerCase();
    if (isLocale(base)) return base;
  }
  return "en";
}

function lookup(messages: Messages, key: string): string | undefined {
  let node: unknown = messages;
  for (const part of key.split(".")) {
    if (typeof node !== "object" || node === null) return undefined;
    node = (node as Record<string, unknown>)[part];
  }
  return typeof node === "string" ? node : undefined;
}

function interpolate(text: string, vars?: Vars): string {
  if (!vars) return text;
  return text.replace(/\{(\w+)\}/g, (match, name: string) =>
    name in vars ? String(vars[name]) : match,
  );
}

type I18n = {
  locale: Locale;
  setLocale: (locale: Locale) => void;
  /** With a numeric `count`, picks the `_one`/`_other` form of the key. */
  t: (key: MessageKey, vars?: Vars) => string;
  /** Looks up a key built at runtime, such as `game.buildings.${kind}`. */
  label: (key: string, fallback?: string, vars?: Vars) => string;
  /** Translates a server refusal code, falling back to a generic message. */
  error: (code: string) => string;
  credits: (cents: number | null | undefined) => string;
  number: (value: number) => string;
  dateTime: (unixSeconds: number) => string;
};

const I18nContext = createContext<I18n | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(detectLocale);

  const setLocale = useCallback((next: Locale) => {
    localStorage.setItem(storageKey, next);
    document.documentElement.lang = next;
    setLocaleState(next);
  }, []);

  const value = useMemo<I18n>(() => {
    document.documentElement.lang = locale;
    const messages = catalogs[locale];
    const numbers = new Intl.NumberFormat(locale);
    const money = new Intl.NumberFormat(locale, {
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    });
    const dates = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" });
    const plurals = new Intl.PluralRules(locale);
    const t = (key: MessageKey, vars?: Vars) => {
      let text: string | undefined;
      if (typeof vars?.count === "number") {
        text =
          lookup(messages, `${key}_${plurals.select(vars.count)}`) ??
          lookup(messages, `${key}_other`);
      }
      return interpolate(text ?? lookup(messages, key) ?? key, vars);
    };
    return {
      locale,
      setLocale,
      t,
      label: (key, fallback, vars) =>
        interpolate(lookup(messages, key) ?? fallback ?? key.split(".").pop() ?? key, vars),
      error: (code) => {
        const text = lookup(messages, `errors.${code}`);
        return text ?? interpolate(messages.errors.unknown, { code });
      },
      credits: (cents) => (cents == null ? "–" : `${money.format(cents / 100)} cr`),
      number: (value) => numbers.format(value),
      dateTime: (unixSeconds) => dates.format(new Date(unixSeconds * 1000)),
    };
  }, [locale, setLocale]);

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18n {
  const value = useContext(I18nContext);
  if (!value) throw new Error("useI18n outside I18nProvider");
  return value;
}
