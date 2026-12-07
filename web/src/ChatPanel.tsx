import { useEffect, useRef, useState } from 'react';
import { ApiError, api } from './api';
import { ensureEvidenceText } from './aiStore';
import type { ChatFrom, ChatMsg } from './types';
import { Msg, ViaTag, errText } from './ui';
import { t } from './i18n';

const QUICK = [
  'Що експерти перевірятимуть у цьому полі і що мені варто розкрити?',
  'Які докази підготувати до цього поля?',
  'Перевір мій текст: чого не вистачає і що звучить як гасло?',
  'Допоможи сформулювати відповідь на основі моїх документів.',
];

/** Чат із моделлю в полі: орієнтири НАЗЯВО, текст поля й уривки документів додаються до запиту автоматично. */
export function ChatPanel({ code, hasText, onInsert }: { code: string; hasText: boolean; onInsert: (text: string, mode: 'replace' | 'append') => void }) {
  const [msgs, setMsgs] = useState<ChatMsg[]>([]);
  const [draft, setDraft] = useState('');
  const [pending, setPending] = useState('');
  const [err, setErr] = useState('');
  const [useText, setUseText] = useState(true);
  const [from, setFrom] = useState<ChatFrom>('all');
  const [confirmClear, setConfirmClear] = useState(false);
  const [copied, setCopied] = useState(-1);
  const [open, setOpen] = useState(false);
  const bottom = useRef<HTMLDivElement>(null);
  const busy = pending !== '';

  useEffect(() => {
    let alive = true;
    setMsgs([]);
    setErr('');
    setDraft('');
    setConfirmClear(false);
    api.chat(code).then((r) => alive && setMsgs(r.messages ?? [])).catch(() => undefined);
    return () => { alive = false; };
  }, [code]);

  useEffect(() => { if (open) bottom.current?.scrollIntoView?.({ block: 'nearest' }); }, [msgs, pending, open]);

  const send = async (text: string) => {
    const message = text.trim();
    if (!message || busy) return;
    setErr('');
    setPending(message);
    try {
      let r;
      try {
        r = await api.sendChat(code, message, useText, from);
      } catch (e) {
        const need = e instanceof ApiError && e.status === 409 ? (e.data as { evidence?: string[] } | null)?.evidence : undefined;
        if (!need || need.length === 0) throw e;
        await ensureEvidenceText(need);
        r = await api.sendChat(code, message, useText, from);
      }
      setMsgs(r.messages ?? []);
      setDraft('');
    } catch (e) {
      setErr(errText(e));
    } finally {
      setPending('');
    }
  };

  const clear = async () => {
    try {
      setMsgs((await api.clearChat(code)).messages ?? []);
      setConfirmClear(false);
    } catch (e) {
      setErr(errText(e));
    }
  };

  const copy = async (i: number, text: string) => {
    try { await navigator.clipboard.writeText(text); setCopied(i); setTimeout(() => setCopied(-1), 1500); } catch { /* буфер недоступний */ }
  };

  return (
    <details className="df" open={open} onToggle={(e) => setOpen((e.target as HTMLDetailsElement).open)} data-testid="chat">
      <summary>
        <b>{t('Чат із моделлю')}</b>
        {msgs.length > 0 && <span className="muted"> · {t('повідомлень: {1}', msgs.length)}</span>}
      </summary>
      <div className="small muted" style={{ margin: '6px 0' }}>
        {t('Модель бачить орієнтири НАЗЯВО для цього поля, а також (за вашим вибором) текст поля, докази й файли ОП. Розмова зберігається лише на цьому комп’ютері й не потрапляє у файл .akop. Запит іде до моделі, обраної в «Налаштуваннях» (гібридний режим: завдання «Чат»).')}
      </div>
      <div className="chat">
        {msgs.length === 0 && !busy && (
          <div className="chat-quick">
            {QUICK.map((q) => (
              <button key={q} className="small" onClick={() => setDraft(t(q))}>{t(q)}</button>
            ))}
          </div>
        )}
        {msgs.map((m, i) => (
          <div key={i} className={`chat-msg ${m.role}`}>
            <div className="chat-text">{m.content}</div>
            {m.role === 'assistant' && (
              <>
                <ViaTag via={m.via} />
                {(m.sources?.length ?? 0) > 0 && (
                  <details>
                    <summary className="small">{t('Матеріали, використані для відповіді')} ({m.sources!.length})</summary>
                    {m.sources!.map((s) => (
                      <div key={s.n} className="src small">
                        <b>{s.doc}</b>
                        {s.heading ? ` › ${s.heading}` : ''}
                        {s.page ? t(' · с. {1}', s.page) : ''}
                        <div className="muted">{s.snippet}</div>
                      </div>
                    ))}
                  </details>
                )}
                <div className="row" style={{ marginTop: 4 }}>
                  {hasText ? (
                    <>
                      <button className="small" onClick={() => onInsert(m.content, 'append')} title={t('Додати відповідь у кінець тексту поля')}>{t('Додати до тексту')}</button>
                      <button className="small" onClick={() => onInsert(m.content, 'replace')} title={t('Замінити текст поля цією відповіддю')}>{t('Замінити текст')}</button>
                    </>
                  ) : (
                    <button className="small" onClick={() => onInsert(m.content, 'replace')}>{t('Вставити в поле')}</button>
                  )}
                  <button className="small" onClick={() => void copy(i, m.content)}>{copied === i ? t('Скопійовано') : t('Копіювати')}</button>
                </div>
              </>
            )}
          </div>
        ))}
        {busy && (
          <>
            <div className="chat-msg user"><div className="chat-text">{pending}</div></div>
            <div className="chat-msg assistant"><div className="chat-text muted">{t('Модель думає… Для локальної моделі це може тривати кілька хвилин.')}</div></div>
          </>
        )}
        <div ref={bottom} />
      </div>
      {err && <Msg kind="err">{err}</Msg>}
      <textarea
        rows={3}
        style={{ width: '100%', boxSizing: 'border-box' }}
        value={draft}
        disabled={busy}
        placeholder={t('Напишіть питання або прохання. Ctrl+Enter — надіслати.')}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); void send(draft); } }}
        maxLength={4000}
      />
      <div className="row" style={{ alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
        <button className="primary" disabled={busy || draft.trim() === ''} onClick={() => void send(draft)}>{t('Надіслати')}</button>
        <label className="small"><input type="checkbox" checked={useText} onChange={(e) => setUseText(e.target.checked)} /> {t('Враховувати текст поля')}</label>
        <label className="small">
          {t('Матеріали')}:{' '}
          <select value={from} onChange={(e) => setFrom(e.target.value as ChatFrom)}>
            <option value="all">{t('докази поля й файли ОП')}</option>
            <option value="evidence">{t('лише докази поля')}</option>
            <option value="sources">{t('лише файли ОП')}</option>
            <option value="none">{t('без документів')}</option>
          </select>
        </label>
        {msgs.length > 0 && !busy && (
          confirmClear ? (
            <>
              <button className="small danger" onClick={() => void clear()}>{t('Так, очистити')}</button>
              <button className="small" onClick={() => setConfirmClear(false)}>{t('Скасувати')}</button>
            </>
          ) : (
            <button className="small" onClick={() => setConfirmClear(true)}>{t('Очистити чат')}</button>
          )
        )}
      </div>
    </details>
  );
}
