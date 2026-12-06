import { useEffect, useState } from 'react';
import { api, fmtDate } from './api';
import type { AuditEvent } from './types';
import { Msg, errText } from './ui';
import { t } from './i18n';

const KIND: Record<string, string> = { DENIED: t('Відмова'), ROLE: t('Роль') };

/** Журнал безпеки (лише адміністратор): відмови в доступі та зміни ролі на цьому комп'ютері. */
export function SecurityTab() {
  const [ev, setEv] = useState<AuditEvent[] | null>(null);
  const [err, setErr] = useState('');
  useEffect(() => {
    api.securityLog().then((r) => setEv(r.events)).catch((e) => setErr(errText(e)));
  }, []);
  return (
    <div className="page">
      <h2>{t('Журнал безпеки')}</h2>
      <div className="small muted" style={{ marginBottom: 8 }}>
        
        {t('Роль обирається без пароля, тому це журнал для прозорості, а не захист від зловмисника: тут видно спроби дій, на які роль не має права, та зміни ролі.')}
      </div>
      {err && <Msg kind="err">{err}</Msg>}
      <div className="card">
        {ev && ev.length === 0 && <div className="muted">{t('Подій ще немає.')}</div>}
        {(ev ?? []).map((e, i) => (
          <div key={i} className="rd-row small">
            <span className="muted" style={{ width: 120 }}>{fmtDate(e.at)}</span>
            <span className={`tag ${e.kind === 'DENIED' ? 'bad' : ''}`}>{KIND[e.kind] ?? e.kind}</span>
            <span style={{ width: 150 }}>{e.role}{e.name ? ` · ${e.name}` : ''}</span>
            <span className="grow">{e.action}{e.note ? ` — ${e.note}` : ''}</span>
          </div>
        ))}
      </div>
    </div>
  );
}
