import { useEffect, useState } from 'react';
import { api } from './api';
import type { Guide } from './types';
import { t } from './i18n';

/** Список-блок; порожній не показується. */
function Block({ title, items, cls }: { title: string; items?: string[] | null; cls?: string }) {
  if (!items || items.length === 0) return null;
  return (
    <div className={cls}>
      <b>{title}</b>
      <ul>
        {items.map((s, i) => (
          <li key={i}>{s}</li>
        ))}
      </ul>
    </div>
  );
}

/** Кнопка: збирає запит на сервері й копіює його для вставки в будь-який зовнішній чат. */
function PromptButton({ code, kind, label, title, disabled }: { code: string; kind: 'review' | 'outline' | 'compose'; label: string; title: string; disabled?: boolean }) {
  const [state, setState] = useState<'idle' | 'done' | 'err'>('idle');
  const [msg, setMsg] = useState('');
  const run = async () => {
    try {
      const p = await api.prompt(code, kind);
      try {
        await navigator.clipboard.writeText(p.text);
      } catch {
        const ta = document.createElement('textarea');
        ta.value = p.text;
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        ta.remove();
      }
      setState('done');
      window.setTimeout(() => setState('idle'), 2000);
    } catch (e) {
      setMsg(e instanceof Error ? e.message : String(e));
      setState('err');
    }
  };
  return (
    <>
      <button disabled={disabled} title={title} onClick={() => void run()}>
        {state === 'done' ? t('Скопійовано ✓') : label}
      </button>
      {state === 'err' && <span className="small" style={{ color: 'var(--bad, #b00020)' }}> {msg}</span>}
    </>
  );
}

/**
 * Орієнтири НАЗЯВО для поля: вимога, що перевіряють експерти, докази, суттєві недоліки, чого не вважають
 * позитивною практикою. Допомагає писати й самостійно перевіряти текст без моделі.
 */
export function GuidePanel({ code, hasText, canPrompt }: { code: string; hasText: boolean; canPrompt: boolean }) {
  const [g, setG] = useState<Guide | null>(null);
  const [err, setErr] = useState('');
  const [open, setOpen] = useState(false);
  useEffect(() => {
    setG(null);
    setErr('');
    if (!open) return;
    let alive = true;
    api.guide(code).then((x) => alive && setG(x)).catch((e: unknown) => alive && setErr(e instanceof Error ? e.message : String(e)));
    return () => {
      alive = false;
    };
  }, [code, open]);
  return (
    <details className="df" open={open} onToggle={(e) => setOpen((e.target as HTMLDetailsElement).open)}>
      <summary>{t('Орієнтири НАЗЯВО для цього поля')}</summary>
      {err && <div className="msg err">{err}</div>}
      {open && !g && !err && <div className="small muted">{t('Завантаження…')}</div>}
      {g && (g.subs ?? []).length === 0 && <div className="small muted">{t('Для цього поля орієнтирів немає.')}</div>}
      {g &&
        (g.subs ?? []).map((s) => (
          <div key={s.id} className="guide-sub">
            <div>
              <b>{t('Підкритерій')} {s.id}. {s.title}</b>
            </div>
            <div className="small">{s.requirement}</div>
            <Block title={t('Що перевіряють експерти')} items={s.checks} />
            <Block title={t('Що має бути в описі')} items={s.write} />
            <Block title={t('Типові докази')} items={s.evidence} />
            <Block title={t('На що зважати: що не вважають позитивною практикою')} items={s.notes} />
            {(s.drawbacks ?? []).length > 0 && (
              <div>
                <b>{t('Суттєві недоліки з Переліку (2026)')}</b>
                <ul>
                  {(s.drawbacks ?? []).map((d) => (
                    <li key={d.code}>
                      <span className="tag bad">{d.code}</span> {d.text}
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </div>
        ))}
      {g && (g.sources ?? []).length > 0 && (
        <div className="small muted">
          {t('Джерела (офіційні матеріали НАЗЯВО):')}{' '}
          {(g.sources ?? []).map((s, i) => (
            <span key={s.url}>
              {i > 0 && ' · '}
              <a href={s.url} target="_blank" rel="noreferrer">{s.title}</a>
            </span>
          ))}
          <div>{t('Це переказ-підказка для гаранта, а не офіційний документ: остаточні вимоги — в оригіналах.')}</div>
        </div>
      )}
      {canPrompt && (
        <div className="row" style={{ marginTop: 8 }}>
          <span className="small muted">{t('Запит для зовнішнього чату (ChatGPT, Grok…):')}</span>
          <PromptButton code={code} kind="review" label={t('Копіювати: перевірка тексту')} title={t('Копіює запит із орієнтирами й вашим текстом')} disabled={!hasText} />
          <PromptButton code={code} kind="outline" label={t('Копіювати: план відповіді')} title={t('Копіює запит на структуру відповіді')} />
          <PromptButton code={code} kind="compose" label={t('Копіювати: текст із моїх фактів')} title={t('Копіює запит із місцем для ваших фактів')} />
        </div>
      )}
    </details>
  );
}
