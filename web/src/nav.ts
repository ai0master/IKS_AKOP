// Передача «куди перейти» між вкладками: вкладка «Заповнення» при відкритті читає поле, яке вказала інша вкладка.
import { t } from './i18n';
let pending = '';
export const goField = (code: string): void => {
  pending = code;
};
export const peekField = (): string => pending;
export const clearField = (): void => {
  pending = '';
};

export type Tab =
  | 'overview' | 'tasks' | 'fill' | 'evidence' | 'audit' | 'readiness' | 'approval' | 'versions'
  | 'sources' | 'matrix' | 'calendar' | 'transfer' | 'remarks' | 'project' | 'settings' | 'security' | 'passport' | 'library' | 'syllabus';

export interface NavItem {
  tab: Tab;
  title: string;
  icon: string;
  group: string;
  /** маршрут API, дозволений ролі, або перелік ролей */
  need: string | string[];
  hint: string;
}

export const NAV: NavItem[] = [
  { tab: 'overview', title: t('Огляд справи'), icon: '🏠', group: t('Робота'), need: 'GET /api/project', hint: t('Стан справи, що робити зараз, наступні кроки') },
  { tab: 'tasks', title: t('Мої задачі'), icon: '✅', group: t('Робота'), need: ['EXECUTOR', 'GUARANTOR', 'QUALITY', 'ADMIN'], hint: t('Призначені поля та виконавці') },
  { tab: 'fill', title: t('Заповнення'), icon: '✍️', group: t('Робота'), need: 'GET /api/project', hint: t('Тексти полів форми ВС') },
  { tab: 'evidence', title: t('Докази'), icon: '📎', group: t('Робота'), need: 'GET /api/project', hint: t('Файли й посилання, що підтверджують тексти') },
  { tab: 'audit', title: t('Аудит і зауваження'), icon: '🔎', group: t('Контроль якості'), need: 'GET /api/comments', hint: t('Перевірка полів, зауваження, верифікація') },
  { tab: 'readiness', title: t('Готовність'), icon: '📊', group: t('Контроль якості'), need: 'GET /api/readiness', hint: t('Що ще блокує подання') },
  { tab: 'approval', title: t('Погодження'), icon: '🖋️', group: t('Контроль якості'), need: ['HEAD', 'QUALITY', 'GUARANTOR', 'ADMIN'], hint: t('Маршрут внутрішнього погодження') },
  { tab: 'versions', title: t('Версії'), icon: '🕘', group: t('Контроль якості'), need: 'GET /api/snapshots', hint: t('Знімки й порівняння') },
  { tab: 'passport', title: t('Паспорт ОП і дати'), icon: '🪪', group: t('Підготовка даних'), need: 'GET /api/project', hint: t('Дані ОП, ключові дати, аудитори') },
  { tab: 'library', title: t('Бібліотека документів'), icon: '🗄️', group: t('Підготовка даних'), need: 'GET /api/library', hint: t('Інституційні документи для багаторазового підключення') },
  { tab: 'syllabus', title: t('Аналіз РПНД'), icon: '🧾', group: t('Підготовка даних'), need: 'POST /api/syllabus/analyze', hint: t('Перевірка силабусів за критеріями 2, 5, 7') },
  { tab: 'sources', title: t('Джерела ОП'), icon: '📚', group: t('Підготовка даних'), need: 'GET /api/sources', hint: t('Файли ОП для помічника') },
  { tab: 'matrix', title: t('Матриця ПРН'), icon: '🧮', group: t('Підготовка даних'), need: 'GET /api/matrix', hint: t('ПРН ↔ ОК ↔ РПНД') },
  { tab: 'calendar', title: t('Терміни'), icon: '📅', group: t('Підготовка даних'), need: 'GET /api/calendar', hint: t('Календар дедлайнів') },
  { tab: 'transfer', title: t('Перенесення в НАЗЯВО'), icon: '📤', group: t('Подання'), need: 'GET /api/transfer', hint: t('Копіювання полів і фіксація подання') },
  { tab: 'remarks', title: t('Експертиза і план'), icon: '🗂️', group: t('Подання'), need: 'GET /api/remarks/report', hint: t('Зауваження ЕГ і ГЕР, план заходів') },
  { tab: 'project', title: t('Файл і журнал'), icon: '💾', group: t('Система'), need: 'GET /api/export', hint: t('Обмін файлом .akop, журнал справи') },
  { tab: 'settings', title: t('Налаштування'), icon: '⚙️', group: t('Система'), need: 'GET /api/settings', hint: t('Локальна модель') },
  { tab: 'security', title: t('Журнал безпеки'), icon: '🛡️', group: t('Система'), need: 'GET /api/audit', hint: t('Відмови в доступі, зміни ролей') },
];

export const navAllowed = (it: NavItem, role: string, allow: string[]): boolean =>
  Array.isArray(it.need) ? it.need.includes(role) : allow.includes(it.need);
