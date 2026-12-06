import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from './api';
import type { Notice } from './types';
import type { Tab } from './nav';
import { t } from './i18n';

/** Дзвіночок сповіщень: терміни, подані поля, зауваження, нові версії документів, запити ЕГ — за роллю. */
export function Notifications({ role, revision, onGo }: { role: string; revision: number; onGo: (t: Tab, field?: string) => void }) {
  const [items, setItems] = useState<Notice[]>([]);
  const [unread, setUnread] = useState(0);
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);

  const load = useCallback(() => {
    if (role === 'EXPERT') return;
    api.notifications().then((r) => { setItems(r.items); setUnread(r.unread); }).catch(() => undefined);
  }, [role]);
  useEffect(() => { load(); }, [load, revision]);
  useEffect(() => {
    const t = window.setInterval(load, 60000);
    return () => window.clearInterval(t);
  }, [load]);
  useEffect(() => {
    if (!open) return;
    const h = (e: MouseEvent) => { if (box.current && !box.current.contains(e.target as Node)) setOpen(false); };
    document.addEventListener('mousedown', h);
    return () => document.removeEventListener('mousedown', h);
  }, [open]);

  if (role === 'EXPERT') return null;
  const mark = (o: { ids?: string[]; all?: boolean }) => api.readNotifications(o).then((r) => { setItems(r.items); setUnread(r.unread); }).catch(() => undefined);

  return (
    <div className="bell" ref={box}>
      <button onClick={() => setOpen(!open)} title={t('Сповіщення')} aria-label={t('Сповіщення')}>🔔{unread > 0 && <span className="cnt">{unread > 99 ? '99+' : unread}</span>}</button>
      {open && (
        <div className="pop">
          <div className="row" style={{ padding: '2px 4px' }}>
            <b className="grow">{t('Сповіщення')}</b>
            {unread > 0 && <button className="link" onClick={() => void mark({ all: true })}>{t('позначити всі прочитаними')}</button>}
          </div>
          {items.length === 0 && <div className="muted" style={{ padding: 10 }}>{t('Нічого нового.')}</div>}
          {items.map((n) => (
            <div key={n.id} className={`notice ${n.severity} ${n.read ? 'read' : ''}`} onClick={() => {
              void mark({ ids: [n.id] });
              if (n.tab) { setOpen(false); onGo(n.tab as Tab, n.tab === 'fill' ? n.ref : undefined); }
            }}>
              <div><b>{n.title}</b></div>
              {n.detail && <div className="small muted">{n.detail}</div>}
            </div>
          ))}
          <div className="small muted" style={{ padding: 6 }}>{t('Сповіщення показуються лише в застосунку: пошта не використовується.')}</div>
        </div>
      )}
    </div>
  );
}
