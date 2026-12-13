import english from "./en.json";
import { serviceMessage } from "./service";

export type Locale = "zh-CN" | "en";
export type Message = keyof typeof english;
type Value = string | number;

export function preferredLocale(saved: string | null, languages: readonly string[]): Locale {
  if (saved === "zh-CN" || saved === "en") return saved;
  for (const language of languages) {
    const base = language.split("-")[0].toLowerCase();
    if (base === "zh") return "zh-CN";
    if (base === "en") return "en";
  }
  return "zh-CN";
}

// A numbered slot can move between languages. In English, {0:file:files}
// picks the singular or plural form using the value of slot 0.
export function interpolate(template: string, values: Value[]) {
  return template.replace(/\{(\d+)(?::([^:{}]+):([^:{}]+))?\}/g, (slot, index, one, many) => {
    const value = values[Number(index)];
    if (value === undefined) return slot;
    if (one) return Number(value) === 1 ? one : many;
    return String(value);
  });
}

export function translator(locale: Locale) {
  const translate = (key: Message, ...values: Value[]) => {
    const template = locale === "en" ? english[key] : key;
    return values.length ? interpolate(template, values) : template;
  };
  return Object.assign(translate, {
    locale,
    // API errors, older notifications and player messages stay in the cache
    // in their original form. Translate them only at the point of display.
    // Music warnings have a bucket/path prefix. Keep it verbatim.
    warning(value: string): string {
      const split = value.indexOf("：");
      if (split < 0) return serviceMessage(value, locale, interpolate);
      const prefix = value.slice(0, split);
      return prefix + (locale === "en" ? ": " : "：") + serviceMessage(value.slice(split + 1), locale, interpolate);
    },
    message(value: string): string {
      return serviceMessage(value, locale, interpolate);
    },
  });
}

export type Translator = ReturnType<typeof translator>;
