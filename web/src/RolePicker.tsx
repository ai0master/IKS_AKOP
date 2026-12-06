import { useState } from 'react';
import { api } from './api';
import type { Me } from './types';
import { Msg, useAction } from './ui';
import { t, q } from './i18n';

const ICON: Record<string, string> = {
  GUARANTOR: '🎓', EXECUTOR: '✍️', AUDITOR: '🔎', HEAD: '🏛️', QUALITY: '📋', ADMIN: '⚙️', EXPERT: '👁️',
};

/** Вибір ролі без логіна й пароля: роль — це режим роботи на цьому комп'ютері. */
export function RolePicker({ me, onDone, onCancel }: { me: Me; onDone: () => void; onCancel?: () => void }) {
  const [role, setRole] = useState(me.chosen ? me.role : '');
  const [name, setName] = useState(me.name);
  const act = useAction();
  const info = me.roles.find((r) => r.id === role);
  const needName = role === 'EXECUTOR';

  const submit = () =>
    act.run(async () => {
      await api.setMe(role, name.trim());
      onDone();
    });

  return (
    <div className={onCancel ? 'modal' : 'page solo'}>
      <div className={onCancel ? 'modal-box' : undefined}>
        <h1 style={{ marginBottom: 4 }}>{me.chosen ? t('Змінити роль') : t('Ласкаво просимо до ІКС АКОП')}</h1>
        <div className="muted" style={{ marginBottom: 12 }}>
          
          {t('Оберіть, у якій ролі ви працюєте зараз. Пароля немає: роль визначає, що показує й дозволяє застосунок. Її можна змінити будь-коли.')}
        </div>
        <div className="roles">
          {me.roles.map((r) => (
            <button key={r.id} className={`role ${role === r.id ? 'on' : ''}`} onClick={() => setRole(r.id)}>
              <span className="ico">{ICON[r.id] ?? '👤'}</span>
              <b>{t(r.short)}</b>
              <span className="small muted">{t(r.title)}</span>
            </button>
          ))}
        </div>
        {info && (
          <div className="card" style={{ marginTop: 12 }}>
            <b>{t(info.title)}</b>
            <div style={{ margin: '4px 0 8px' }}>{t(info.about)}</div>
            <div className="row">
              <input
                className="grow"
                placeholder={needName ? t('Ваше прізвище та ініціали (обов’язково)') : t('Ваше прізвище та ініціали (для журналу й зауважень)')}
                value={name}
                onChange={(e) => setName(e.target.value)}
                onKeyDown={(e) => e.key === 'Enter' && role && (!needName || name.trim()) && void submit()}
              />
              <button className="primary" disabled={act.busy || !role || (needName && !name.trim())} onClick={() => void submit()}>
                
                {t('Продовжити як {1}', q(t(info.short)))}
              </button>
              {onCancel && <button onClick={onCancel}>{t('Скасувати')}</button>}
            </div>
            {needName && <div className="small muted" style={{ marginTop: 6 }}>{t('За цим іменем вам показуються призначені поля — введіть його так само, як його вписав гарант.')}</div>}
            {act.error && <Msg kind="err">{act.error}</Msg>}
          </div>
        )}
        {!info && onCancel && <div style={{ marginTop: 10 }}><button onClick={onCancel}>{t('Скасувати')}</button></div>}
      </div>
    </div>
  );
}
