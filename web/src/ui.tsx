import type { Via } from './types';
import { useCallback, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { t } from './i18n';

export function Msg({ kind, children }: { kind: 'err' | 'info' | 'ok'; children: ReactNode }) {
  return <div className={`msg ${kind}`}>{children}</div>;
}

export const errText = (e: unknown): string => (e instanceof Error ? e.message : String(e));

/** Виконує асинхронну дію і тримає стан «виконується» та помилку. */
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const run = useCallback(async <T,>(fn: () => Promise<T>): Promise<T | undefined> => {
    setBusy(true);
    setError('');
    try {
      return await fn();
    } catch (e) {
      setError(errText(e));
      return undefined;
    } finally {
      setBusy(false);
    }
  }, []);
  return { busy, error, run, setError };
}

export function Counter({ length, limit }: { length: number; limit: number }) {
  const cls = length > limit ? 'over' : length > limit * 0.9 ? 'near' : '';
  return (
    <span className={`counter ${cls}`}>
      {length} / {limit}
      {length > limit ? t(' (перевищено на {1})', length - limit) : ''}
    </span>
  );
}

export function CopyButton({ text, label = t('Копіювати') }: { text: string; label?: string }) {
  const [done, setDone] = useState(false);
  const timer = useRef<number>();
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      const ta = document.createElement('textarea');
      ta.value = text;
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
    }
    setDone(true);
    timer.current = window.setTimeout(() => setDone(false), 1500);
  };
  return <button onClick={copy}>{done ? t('Скопійовано ✓') : label}</button>;
}

export const STATE_LABELS: Record<string, string> = {
  DRAFT: t('Чернетка'),
  SELF_ASSESSMENT: t('Самооцінювання'),
  INTERNAL_AUDIT: t('Внутрішня перевірка'),
  REVISION_REQUIRED: t('Потрібне доопрацювання'),
  APPROVAL_PENDING: t('Очікує затвердження'),
  READY_FOR_SUBMISSION: t('Готово до подання'),
  EXTERNAL_REVIEW: t('Зовнішня експертиза'),
  POST_ACCREDITATION: t('Після акредитації'),
  ARCHIVED: t('Архів'),
};

export const NEXT_STATES: Record<string, string[]> = {
  DRAFT: ['SELF_ASSESSMENT'],
  SELF_ASSESSMENT: ['INTERNAL_AUDIT'],
  INTERNAL_AUDIT: ['REVISION_REQUIRED', 'APPROVAL_PENDING'],
  REVISION_REQUIRED: ['INTERNAL_AUDIT'],
  APPROVAL_PENDING: ['READY_FOR_SUBMISSION', 'REVISION_REQUIRED'],
  READY_FOR_SUBMISSION: ['EXTERNAL_REVIEW'],
  EXTERNAL_REVIEW: ['POST_ACCREDITATION'],
  POST_ACCREDITATION: ['ARCHIVED'],
};

export const LEVELS: Record<string, string> = { B: t('Бакалавр'), M: t('Магістр'), PhD: t('Доктор філософії') };

/** Позначка: яка модель і де обробила запит (для гібридного режиму). */
export function ViaTag({ via }: { via?: Via }) {
  if (!via) return null;
  return (
    <div className="small muted" title={via.profile === 'cloud' ? t('Текст оброблено в хмарі OpenAI') : t('Текст оброблено на цьому комп’ютері')}>
      {via.profile === 'cloud' ? '☁' : '⌂'} {via.model}
      {via.fallback ? ` · ${t('резервний профіль: основний не впорався')}` : ''}
    </div>
  );
}
