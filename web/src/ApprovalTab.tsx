import { useState } from 'react';
import { api, fmtDate } from './api';
import type { ProjectView } from './types';
import { Msg, STATE_LABELS, useAction } from './ui';
import { useMe } from './me';
import { t, q } from './i18n';

/** Маршрут внутрішнього погодження: завідувач кафедри → декан → відділ якості → проректор. */
export function ApprovalTab({ view, onView }: { view: ProjectView; onView: (v: ProjectView) => void }) {
  const me = useMe();
  const p = view.project!;
  const ap = p.case.approval;
  const steps = ap.steps ?? [];
  const act = useAction();
  const [comment, setComment] = useState('');
  const st = p.case.state;
  const decide = (approve: boolean) =>
    act.run(async () => {
      onView(await api.decide(approve, comment));
      setComment('');
    });

  return (
    <div className="page">
      <h2>{t('Погодження справи')}</h2>
      <div className="small muted" style={{ marginBottom: 8 }}>
        
        {t('Маршрут створюється, коли справу передано на затвердження. Кроки йдуть послідовно; відхилення (з коментарем) повертає справу на доопрацювання, а останнє погодження переводить її в «Готово до подання» і створює незмінний знімок.')}
      </div>
      <div className="card">
        <div className="row"><b>{t('Стан справи:')}</b> <span className="tag">{STATE_LABELS[st]}</span>{ap.round > 0 && <span className="small muted">{t('коло погодження №')} {ap.round}</span>}</div>
        {steps.length === 0 ? (
          <div className="muted" style={{ marginTop: 8 }}>{t('Маршрут ще не створено: спершу всі поля мають бути верифіковані аудитором, а справа — передана на затвердження.')}</div>
        ) : (
          <div style={{ marginTop: 8 }}>
            {steps.map((s) => {
              const cur = st === 'APPROVAL_PENDING' && s.status === 'PENDING' && steps.find((x) => x.status === 'PENDING')?.n === s.n;
              return (
                <div key={s.n} className={`ap-step ${s.status.toLowerCase()} ${cur ? 'cur' : ''}`}>
                  <span className="n">{s.status === 'APPROVED' ? '✓' : s.status === 'REJECTED' ? '✗' : s.n}</span>
                  <div className="grow">
                    <b>{t(s.title)}</b>
                    <div className="small muted">
                      {s.status === 'PENDING' ? (cur ? t('очікує рішення') : t('очікує попередніх кроків')) : `${s.status === 'APPROVED' ? t('погоджено') : t('відхилено')}: ${s.by ?? ''} · ${fmtDate(s.at)}`}
                    </div>
                    {s.comment && <div className="small">{q(s.comment)}</div>}
                  </div>
                  <span className="tag">{t(me.roles.find((r) => r.id === s.role)?.short ?? s.role)}</span>
                </div>
              );
            })}
          </div>
        )}
      </div>
      {me.canApprove && me.currentStep && (
        <div className="card">
          <h3 style={{ marginTop: 0 }}>{t('Ваше рішення: крок')} {me.currentStep.n} {q(t(me.currentStep.title))}</h3>
          <textarea rows={3} placeholder={t('Коментар (для відхилення обов’язковий)')} value={comment} onChange={(e) => setComment(e.target.value)} />
          <div className="row" style={{ marginTop: 6 }}>
            <button className="primary" disabled={act.busy} onClick={() => void decide(true)}>{t('Погодити')}</button>
            <button className="danger" disabled={act.busy || !comment.trim()} onClick={() => void decide(false)}>{t('Відхилити й повернути на доопрацювання')}</button>
          </div>
          {act.error && <Msg kind="err">{act.error}</Msg>}
        </div>
      )}
      {st === 'APPROVAL_PENDING' && !me.canApprove && me.currentStep && (
        <div className="small muted">{t('Поточний крок «')}{t(me.currentStep.title)}{t('» вирішує роль «')}{t(me.roles.find((r) => r.id === me.currentStep!.role)?.short ?? '')}{t('». Змініть роль, якщо ви працюєте за цього керівника.')}</div>
      )}
    </div>
  );
}
