import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from './api';
import type { CalEvent, CalendarResponse, Deadline } from './types';
import { Msg, errText } from './ui';
import { t } from './i18n';

const KIND_LABEL: Record<string, string> = { remark: t('зауваження'), evidence: t('чинність доказу'), deadline: t('мій термін') };
const KIND_CLS: Record<string, string> = { remark: 'warn', evidence: '', deadline: 'ok' };

const fmt = (iso: string) => {
  const [y, m, d] = iso.split('-');
  return `${d}.${m}.${y}`;
};
const daysText = (n: number) =>
  n < 0 ? t('прострочено на {1} дн.', -n) : n === 0 ? t('сьогодні') : n === 1 ? t('завтра') : t('через {1} дн.', n);

function group(e: CalEvent): string {
  if (e.days < 0) return t('0 Прострочено');
  if (e.days <= 7) return t('1 Найближчі 7 днів');
  if (e.days <= 31) return t('2 До кінця місяця');
  if (e.days <= 92) return t('3 Найближчі три місяці');
  return t('4 Пізніше');
}

export function CalendarTab({ onGo }: { onGo: (tab: 'remarks' | 'evidence') => void }) {
  const [cal, setCal] = useState<CalendarResponse | null>(null);
  const [err, setErr] = useState('');
  const [title, setTitle] = useState('');
  const [date, setDate] = useState('');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [showDone, setShowDone] = useState(false);

  const load = useCallback(async () => {
    try {
      setCal(await api.calendar());
    } catch (e) {
      setErr(errText(e));
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  const act = async (fn: () => Promise<CalendarResponse>) => {
    setErr('');
    setBusy(true);
    try {
      setCal(await fn());
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const add = async () => {
    await act(() => api.addDeadline({ title, date, note }));
    setTitle('');
    setNote('');
    setDate('');
  };

  const groups = useMemo(() => {
    const m = new Map<string, CalEvent[]>();
    for (const e of cal?.events ?? []) {
      const g = group(e);
      m.set(g, [...(m.get(g) ?? []), e]);
    }
    return [...m.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [cal]);

  return (
    <div className="page">
      <div className="card">
        <div className="row">
          <h2 style={{ margin: 0 }}>{t('Календар термінів')}</h2>
          <div className="grow" />
          <a className="btnlink" href="/api/calendar.ics" download="akop-terminy.ics" title={t('Файл для Outlook, Google Calendar, Apple Calendar')}>
            
            {t('Завантажити .ics')}
          </a>
        </div>
        <p className="small muted">
          
          {t('Тут зібрано дати з усього проєкту: терміни усунення зауважень (вкладка «Зауваження»), закінчення чинності доказів (вкладка «Докази») і ваші власні терміни. У файлі .ics кожна дата має нагадування за 7 днів. Файл — знімок на сьогодні: після змін завантажте його ще раз (події мають сталі коди, тож календар оновить їх, а не продублює).')}
        </p>
        {err && <Msg kind="err">{err}</Msg>}
        <div className="row" style={{ alignItems: 'flex-end' }}>
          <label className="cal-f grow">
            
            {t('Новий термін')}
            <input value={title} maxLength={200} placeholder={t('Напр. «Подати ВС в НАЗЯВО»')} onChange={(e) => setTitle(e.target.value)} />
          </label>
          <label className="cal-f">
            
            {t('Дата')}
            <input type="date" value={date} onChange={(e) => setDate(e.target.value)} />
          </label>
          <label className="cal-f grow">
            
            {t('Примітка')}
            <input value={note} maxLength={1000} onChange={(e) => setNote(e.target.value)} />
          </label>
          <button className="primary" disabled={busy || !title.trim() || !date} onClick={() => void add()}>
            
            {t('Додати')}
          </button>
        </div>
      </div>

      {cal && cal.events.length === 0 && <Msg kind="info">{t('Дат поки немає. Вони з’являться, коли ви призначите терміни зауваженням, вкажете чинність доказів або додасте власний термін.')}</Msg>}
      {groups.map(([g, list]) => (
        <div className="card" key={g}>
          <h3 style={{ marginTop: 0 }}>
            {g.slice(2)} <span className="small muted">{list.length}</span>
          </h3>
          {list.map((e) => (
            <div className="rd-row" key={e.uid}>
              <div style={{ width: 100 }}>
                <b>{fmt(e.date)}</b>
                <div className={`small ${e.late ? 'late' : 'muted'}`}>{daysText(e.days)}</div>
              </div>
              <div className="grow">
                <div>
                  <span className={`tag ${KIND_CLS[e.kind]}`}>{KIND_LABEL[e.kind]}</span> {e.title}
                </div>
                {e.detail && <div className="small muted">{e.detail}</div>}
              </div>
              {e.kind === 'deadline' ? (
                <>
                  <button disabled={busy} onClick={() => void act(() => api.updateDeadline(e.ref, { done: true }))}>
                    
                    {t('Виконано')}
                  </button>
                  <button className="danger" disabled={busy} onClick={() => void act(() => api.deleteDeadline(e.ref))}>
                    
                    {t('Видалити')}
                  </button>
                </>
              ) : (
                <button onClick={() => onGo(e.kind === 'remark' ? 'remarks' : 'evidence')}>{t('Відкрити')}</button>
              )}
            </div>
          ))}
        </div>
      ))}

      {cal && (cal.done ?? []).length > 0 && (
        <div className="card">
          <button className="linkbtn" onClick={() => setShowDone(!showDone)}>
            {showDone ? t('Сховати') : t('Показати')}  {t('виконані терміни (')}{cal.done?.length})
          </button>
          {showDone &&
            (cal.done ?? []).map((d: Deadline) => (
              <div className="rd-row" key={d.id}>
                <div style={{ width: 100 }}>{fmt(d.date)}</div>
                <div className="grow muted">
                  <s>{d.title}</s>
                </div>
                <button disabled={busy} onClick={() => void act(() => api.updateDeadline(d.id, { done: false }))}>
                  
                  {t('Повернути')}
                </button>
                <button className="danger" disabled={busy} onClick={() => void act(() => api.deleteDeadline(d.id))}>
                  
                  {t('Видалити')}
                </button>
              </div>
            ))}
        </div>
      )}
    </div>
  );
}
