// Стан запитів до моделі живе поза компонентом поля: перехід на інше поле чи вкладку
// не скасовує запит і не стирає отримані пропозиції. Ключ — код поля.
import { useSyncExternalStore } from 'react';
import { ApiError, api } from './api';
import { extractPdfText } from './pdf';
import type { DraftResult, Outline, ProjectView, Review, SecondOpinion } from './types';
import { errText } from './ui';
import { t } from './i18n';

/** Для PDF-доказів без збереженого тексту: прочитати текст у браузері й передати серверу. */
export async function ensureEvidenceText(ids: string[]): Promise<void> {
  for (const id of ids) {
    const res = await fetch(`/api/evidence/${id}/file`);
    if (!res.ok) throw new Error(t('Не вдалося прочитати файл доказу'));
    const text = await extractPdfText(new File([await res.blob()], 'evidence.pdf', { type: 'application/pdf' }));
    if (!text.trim()) throw new Error(t('У PDF немає текстового шару (схоже на скан) — перевірте документ вручну'));
    await api.putEvidenceText(id, text);
  }
}

export type AiKind = 'review' | 'review2' | 'outline' | 'draft' | 'factcheck';

export interface FieldAi {
  busy: AiKind | '';
  error: string;
  review: Review | null;
  opinion: SecondOpinion | null; // друга думка: локальна й хмарна модель паралельно
  reviewedText: string; // текст, який перевірялася модель
  outline: Outline | null;
  draft: DraftResult | null;
}

const EMPTY: FieldAi = { busy: '', error: '', review: null, opinion: null, reviewedText: '', outline: null, draft: null };
const states = new Map<string, FieldAi>();
const listeners = new Set<() => void>();
let version = 0;

function set(code: string, patch: Partial<FieldAi>) {
  states.set(code, { ...(states.get(code) ?? EMPTY), ...patch });
  version++;
  listeners.forEach((l) => l());
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => void listeners.delete(l);
};

/** Стан помічника для одного поля. */
export function useFieldAi(code: string): FieldAi {
  return useSyncExternalStore(subscribe, () => states.get(code) ?? EMPTY);
}

/** Коди полів, для яких зараз іде запит (для позначки в списку). */
export function useBusyCodes(): string[] {
  useSyncExternalStore(subscribe, () => version);
  return [...states].filter(([, s]) => s.busy).map(([c]) => c);
}

/** Поле, яке зараз відкрите, реєструє можливість вставити чернетку. */
export interface Inserter {
  isEmpty: () => boolean;
  insert: (text: string) => void;
}
const inserters = new Map<string, Inserter>();
export function registerInserter(code: string, ins: Inserter): () => void {
  inserters.set(code, ins);
  return () => {
    if (inserters.get(code) === ins) inserters.delete(code);
  };
}

let viewSink: ((v: ProjectView) => void) | null = null;
/** App передає сюди оновлення проєкту: відповіді фонових запитів змінюють картки фактів. */
export function setViewSink(fn: ((v: ProjectView) => void) | null) {
  viewSink = fn;
}

async function run(code: string, kind: AiKind, job: () => Promise<void>) {
  if (states.get(code)?.busy) return;
  set(code, { busy: kind, error: '' });
  try {
    await job();
  } catch (e) {
    set(code, { error: errText(e) });
  } finally {
    set(code, { busy: '' });
  }
}

export const aiActions = {
  review: (code: string, text: string) =>
    run(code, 'review', async () => {
      const review = await api.aiReview(code, text);
      set(code, { review, reviewedText: text });
    }),
  review2: (code: string, text: string) =>
    run(code, 'review2', async () => {
      const opinion = await api.aiReview2(code, text);
      set(code, { opinion, reviewedText: text });
    }),
  outline: (code: string) =>
    run(code, 'outline', async () => {
      set(code, { outline: await api.aiOutline(code) });
    }),
  /** Чернетка з файлів ОП або з доказів поля; для PDF-доказів текст спершу читається в браузері й кешується на сервері. */
  draft: (code: string, from: 'sources' | 'evidence' = 'sources') =>
    run(code, 'draft', async () => {
      let d: DraftResult;
      try {
        d = await api.aiDraft(code, from);
      } catch (e) {
        const need = e instanceof ApiError && e.status === 409 ? (e.data as { evidence?: string[] } | null)?.evidence : undefined;
        if (!need || need.length === 0) throw e;
        await ensureEvidenceText(need);
        d = await api.aiDraft(code, from);
      }
      const ins = inserters.get(code);
      if (d.found && d.text && ins && ins.isEmpty()) {
        ins.insert(d.text); // поле відкрите й порожнє — вставляємо одразу
        set(code, { draft: { ...d, text: '' } });
      } else {
        set(code, { draft: d }); // користувач пішов або почав писати — лишаємо як пропозицію
      }
    }),
  /** Перевірка факту: для PDF текст спершу читається в браузері й кешується на сервері. */
  factcheck: (factId: string) =>
    run(`fact:${factId}`, 'factcheck', async () => {
      let v: ProjectView;
      try {
        v = await api.aiFactCheck(factId);
      } catch (e) {
        if (!(e instanceof ApiError) || e.status !== 409) throw e;
        const fact = (await api.project()).project?.case.facts?.find((f) => f.id === factId);
        if (!fact) throw e;
        const res = await fetch(`/api/evidence/${fact.evidence}/file`);
        if (!res.ok) throw new Error(t('Не вдалося прочитати файл доказу'));
        const text = await extractPdfText(new File([await res.blob()], 'evidence.pdf', { type: 'application/pdf' }));
        if (!text.trim()) throw new Error(t('У PDF немає текстового шару (схоже на скан) — перевірте документ вручну'));
        await api.putEvidenceText(fact.evidence, text);
        v = await api.aiFactCheck(factId);
      }
      viewSink?.(v);
    }),
  closeDraft: (code: string) => set(code, { draft: null }),
  clearDraftText: (code: string) => {
    const d = states.get(code)?.draft;
    if (d) set(code, { draft: { ...d, text: '' } });
  },
};
