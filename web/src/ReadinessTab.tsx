import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from './api';
import type { ReadinessIssue, ReadinessReport, Severity } from './types';
import { Msg, errText } from './ui';
import { t } from './i18n';

const SEV_LABEL: Record<Severity, string> = { blocker: t('Блокує подання'), warning: t('Попередження'), info: t('До відома') };
const SEV_CLS: Record<Severity, string> = { blocker: 'bad', warning: 'warn', info: '' };
const GO_LABEL: Record<string, string> = {
  fill: t('До поля'),
  evidence: t('До доказів'),
  remarks: t('До зауважень'),
  transfer: t('До перенесення'),
  matrix: t('До матриці'),
};

interface Props {
  onGo: (tab: ReadinessIssue['tab'], field?: string) => void;
  onLoaded: (r: ReadinessReport) => void;
}

export function ReadinessTab({ onGo, onLoaded }: Props) {
  const [rep, setRep] = useState<ReadinessReport | null>(null);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [show, setShow] = useState<'main' | 'all' | 'blocker'>('main');

  const load = useCallback(async () => {
    setBusy(true);
    setErr('');
    try {
      const r = await api.readiness();
      setRep(r);
      onLoaded(r);
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  }, [onLoaded]);
  useEffect(() => {
    void load();
  }, [load]);

  const shown = useMemo(() => {
    if (!rep) return [];
    return rep.issues.filter((i) => (show === 'all' ? true : show === 'blocker' ? i.severity === 'blocker' : i.severity !== 'info'));
  }, [rep, show]);

  return (
    <div className="page">
      <div className="card">
        <div className="row">
          <h2 style={{ margin: 0 }}>{t('Готовність до подання')}</h2>
          <div className="grow" />
          <button onClick={() => void load()} disabled={busy}>
            {busy ? t('Перевіряю…') : t('Перевірити знову')}
          </button>
        </div>
        {err && <Msg kind="err">{err}</Msg>}
        {rep && (
          <>
            <p className="small muted">
              
              {t('Перевірка локальна, без моделі: порожні й задовгі поля, непозначені готовими тексти, заповнювачі (TODO, ???), літери, яких немає в українській, однакові тексти в різних полях, прострочені докази, непідтверджені факти, матриця ПРН і РПНД, неусунуті зауваження експертів.')}
            </p>
            <div className="row" style={{ margin: '8px 0' }}>
              <span className={`tag ${rep.canSubmit ? (rep.warnings ? 'warn' : 'ok') : 'bad'}`}>
                {rep.canSubmit ? (rep.warnings ? t('Можна, але є попередження') : t('Готово до подання')) : t('Подавати рано')}
              </span>
              <span className="small">{rep.hint}</span>
            </div>
            <div className="bar" title={t('Поля, що заповнені, у межах ліміту й позначені готовими')}>
              <i style={{ width: `${rep.percent}%` }} />
            </div>
            <div className="small muted" style={{ marginTop: 4 }}>
              
              {t('Готових полів')} {rep.ready}  {t('із')} {rep.fields}  {t('(заповнено')} {rep.filled}) · {rep.percent}%
            </div>
            <div className="row" style={{ marginTop: 10 }}>
              <span className="tag bad">{t('блокують:')} {rep.blockers}</span>
              <span className="tag warn">{t('попередження:')} {rep.warnings}</span>
              <span className="tag">{t('до відома:')} {rep.infos}</span>
              <div className="grow" />
              <label className="small">
                
                {t('Показати:')}{' '}
                <select value={show} onChange={(e) => setShow(e.target.value as typeof show)}>
                  <option value="main">{t('блокувальні й попередження')}</option>
                  <option value="blocker">{t('лише блокувальні')}</option>
                  <option value="all">{t('усе, з довідковим')}</option>
                </select>
              </label>
            </div>
          </>
        )}
      </div>

      {rep && shown.length === 0 && <Msg kind="ok">{t('У цьому розрізі знахідок немає.')}</Msg>}
      {(['blocker', 'warning', 'info'] as Severity[]).map((sev) => {
        const all = shown.filter((i) => i.severity === sev);
        if (!all.length) return null;
        const empties = all.filter((i) => i.code === 'EMPTY');
        const list = all.filter((i) => i.code !== 'EMPTY');
        const row = (i: ReadinessIssue, k: number) => (
          <div className="rd-row" key={`${i.code}-${i.field ?? ''}-${i.ref ?? ''}-${k}`}>
            <div className="grow">
              {(i.field || i.title) && (
                <div className="small">
                  <b>{i.field ? `${i.field} ` : ''}</b>
                  <span className="muted">{i.title}</span>
                </div>
              )}
              <div>{i.message}</div>
            </div>
            <button onClick={() => onGo(i.tab, i.field)}>{GO_LABEL[i.tab] ?? t('Перейти')}</button>
          </div>
        );
        return (
          <div className="card" key={sev}>
            <h3 style={{ marginTop: 0 }}>
              <span className={`tag ${SEV_CLS[sev]}`}>{SEV_LABEL[sev]}</span> <span className="muted small">{all.length}</span>
            </h3>
            {list.map(row)}
            {empties.length > 0 && (
              <details open={list.length === 0}>
                <summary>
                  
                  {t('Порожні поля:')} {empties.length}
                  <span className="small muted">  {t('(спершу виправте знахідки вище, якщо вони є)')}</span>
                </summary>
                {empties.map(row)}
              </details>
            )}
          </div>
        );
      })}
    </div>
  );
}
