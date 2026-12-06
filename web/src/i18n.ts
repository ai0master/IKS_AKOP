import { EN } from './en';

export type Lang = 'uk' | 'en';
let current: Lang = 'uk';

export const setLang = (l: Lang): void => { current = l; };
export const getLang = (): Lang => current;
/** Мова для дат і чисел. */
export const locale = (): string => (current === 'en' ? 'en-GB' : 'uk-UA');

/**
 * Переклад рядка інтерфейсу. Ключ — український текст; `{1}`, `{2}` … замінюються аргументами.
 * Рядка немає у словнику — показується український оригінал (нічого не ламається).
 */
export function t(key: string, ...args: Array<string | number>): string {
  const s = current === 'en' ? EN[key] ?? key : key;
  return args.length ? s.replace(/\{(\d+)\}/g, (m, i) => (args[Number(i) - 1] !== undefined ? String(args[Number(i) - 1]) : m)) : s;
}

/** Лапки навколо значення: «…» українською, “…” англійською. */
export const q = (s: string): string => (current === 'en' ? `“${s}”` : `«${s}»`);
