import { useCallback, useEffect, useState } from 'react';
import { api, fmtDate } from './api';
import type { DiffResponse, DiffSeg, FieldChange, ProjectView, SnapshotMeta } from './types';
import { Msg, STATE_LABELS, errText } from './ui';
import { t, q } from './i18n';

const KIND: Record<string, string> = { manual: t('ваш знімок'), auto: t('авто'), import: t('перед злиттям файлу'), state: t('перед зміною') };
const CHANGE: Record<string, string> = { added: t('додано'), removed: t('очищено'), changed: t('змінено'), ready: t('статус «готово»') };
const RSTATUS: Record<string, string> = { open: t('не усунуто'), progress: t('у роботі'), done: t('усунуто'), dismissed: t('не потребує дії'), '': '—' };

function Segs({ segs }: { segs: DiffSeg[] }) {
  return (
    <div className="df-text">
      {segs.map((s, i) =>
        s.op === '+' ? (
          <ins key={i}>{s.text}</ins>
        ) : s.op === '-' ? (
          <del key={i}>{s.text}</del>
        ) : (
          <span key={i}>{s.text}</span>
        ),
      )}
    </div>
  );
}

export function VersionsTab({ onView }: { onView: (v: ProjectView) => void }) {
  const [list, setList] = useState<SnapshotMeta[]>([]);
  const [name, setName] = useState('');
  const [err, setErr] = useState('');
  const [info, setInfo] = useState('');
  const [busy, setBusy] = useState(false);
  const [from, setFrom] = useState('');
  const [against, setAgainst] = useState('current');
  const [diff, setDiff] = useState<DiffResponse | null>(null);

  const reload = useCallback(async () => {
    try {
      setList((await api.snapshots()).snapshots);
    } catch (e) {
      setErr(errText(e));
    }
  }, []);
  useEffect(() => {
    void reload();
  }, [reload]);

  const open = useCallback(async (id: string, ag: string) => {
    setErr('');
    setBusy(true);
    try {
      setDiff(await api.diffSnapshot(id, ag === 'current' ? undefined : ag));
      setFrom(id);
      setAgainst(ag);
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  }, []);

  const create = async () => {
    setErr('');
    setInfo('');
    setBusy(true);
    try {
      const r = await api.createSnapshot(name);
      setList(r.snapshots);
      setName('');
      setInfo(t('Знімок «{1}» збережено.', r.snapshot.name));
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const remove = async (id: string) => {
    if (!window.confirm(t('Видалити знімок? Це не змінює поточний проєкт.'))) return;
    setErr('');
    try {
      setList((await api.deleteSnapshot(id)).snapshots);
      if (from === id) setDiff(null);
    } catch (e) {
      setErr(errText(e));
    }
  };

  const restore = async (c: FieldChange) => {
    if (!diff) return;
    if (!window.confirm(t('Повернути поле {1} до тексту зі знімка «{2}»? Поточний текст перед цим збережеться в окремому знімку.', c.code, diff.from.name))) return;
    setErr('');
    setInfo('');
    try {
      const v = await api.restoreField(diff.from.id, c.code);
      onView(v);
      setInfo(t('Поле {1} повернуто. Статус «готово» знято — перегляньте текст.', c.code));
      await open(diff.from.id, against);
      await reload();
    } catch (e) {
      setErr(errText(e));
    }
  };

  const d = diff?.diff;
  const label = (s: SnapshotMeta) => `${fmtDate(s.at)} — ${s.name}`;

  return (
    <div className="page">
      <div className="card">
        <h2>{t('Версії проєкту')}</h2>
        <p className="small muted">
          
          {t('Знімок — повна копія відповідей, доказів, фактів і зауважень на певний момент. Застосунок сам робить знімок перед сеансом роботи (не частіше за раз на 6 годин), перед зміною стану справи й перед злиттям файлу .akop. Знімки лежать у папці даних і до .akop не входять.')}
        </p>
        <div className="row">
          <input
            style={{ flex: 1, minWidth: 220 }}
            placeholder={t('Назва знімка, напр. «Версія для кафедри 05.12»')}
            value={name}
            maxLength={120}
            onChange={(e) => setName(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && void create()}
          />
          <button className="primary" onClick={() => void create()} disabled={busy}>
            
            {t('Зберегти знімок')}
          </button>
        </div>
        {err && <Msg kind="err">{err}</Msg>}
        {info && <Msg kind="ok">{info}</Msg>}
      </div>

      <div className="card">
        <h3 style={{ marginTop: 0 }}>{t('Знімки (')}{list.length})</h3>
        {list.length === 0 && <div className="muted small">{t('Знімків ще немає.')}</div>}
        {list.map((s) => (
          <div className={`rd-row ${from === s.id ? 'sel' : ''}`} key={s.id}>
            <div className="grow">
              <div>
                <b>{s.name}</b> <span className="tag">{KIND[s.kind] ?? s.kind}</span>
              </div>
              <div className="small muted">
                {fmtDate(s.at)}  {t('· ревізія')} {s.revision} · {STATE_LABELS[s.state] ?? s.state}  {t('· заповнено полів')} {s.filled}{t(', готових')} {s.ready}
              </div>
            </div>
            <button onClick={() => void open(s.id, 'current')} disabled={busy}>
              
              {t('Що змінилося відтоді')}
            </button>
            <button className="danger" onClick={() => void remove(s.id)}>
              
              {t('Видалити')}
            </button>
          </div>
        ))}
      </div>

      {diff && d && (
        <div className="card">
          <div className="row">
            <h3 style={{ margin: 0 }}>{t('Порівняння')}</h3>
            <label className="small">
              {q(diff.from.name)} →{' '}
              <select value={against} onChange={(e) => void open(from, e.target.value)}>
                <option value="current">{t('поточний стан')}</option>
                {list
                  .filter((s) => s.id !== from)
                  .map((s) => (
                    <option key={s.id} value={s.id}>
                      {label(s)}
                    </option>
                  ))}
              </select>
            </label>
          </div>
          {d.total === 0 && <Msg kind="ok">{t('Відмінностей немає.')}</Msg>}
          {d.stateTo && (
            <p className="small">
              
              {t('Стан справи:')} {STATE_LABELS[d.stateFrom ?? ''] ?? d.stateFrom} → <b>{STATE_LABELS[d.stateTo] ?? d.stateTo}</b>
            </p>
          )}

          {d.fields.length > 0 && <h3>{t('Поля (')}{d.fields.length})</h3>}
          {d.fields.map((c, i) => (
            <details key={c.code} className="df" open={i < 3}>
              <summary>
                <b>{c.code}</b> {c.title}{' '}
                <span className={`tag ${c.kind === 'added' ? 'ok' : c.kind === 'removed' ? 'bad' : 'warn'}`}>{CHANGE[c.kind]}</span>
                {c.kind !== 'ready' && (
                  <span className="small muted">
                    {' '}
                    +{c.added} / −{c.removed}  {t('слів ·')} {c.oldLen} → {c.newLen}  {t('симв.')}
                  </span>
                )}
                {c.oldReady !== c.newReady && (
                  <span className="small muted">  {t('· готовність:')} {c.oldReady ? t('так') : t('ні')} → {c.newReady ? t('так') : t('ні')}</span>
                )}
              </summary>
              {c.segs && c.segs.length > 0 && <Segs segs={c.segs} />}
              {against === 'current' && c.kind !== 'ready' && (
                <div style={{ margin: '6px 0' }}>
                  <button onClick={() => void restore(c)}>{t('Повернути цей текст зі знімка')}</button>
                </div>
              )}
            </details>
          ))}

          {(d.evidenceAdded.length > 0 || d.evidenceRemoved.length > 0) && <h3>{t('Докази')}</h3>}
          {d.evidenceAdded.map((e) => (
            <div key={e.id} className="small">
              <span className="tag ok">{t('додано')}</span> {e.label}
            </div>
          ))}
          {d.evidenceRemoved.map((e) => (
            <div key={e.id} className="small">
              <span className="tag bad">{t('видалено')}</span> {e.label}
            </div>
          ))}

          {(d.factsAdded.length > 0 || d.factsRemoved.length > 0 || d.factsChanged.length > 0) && <h3>{t('Факти')}</h3>}
          {d.factsAdded.map((e) => (
            <div key={e.id} className="small">
              <span className="tag ok">{t('додано')}</span> {e.label}
            </div>
          ))}
          {d.factsChanged.map((e) => (
            <div key={e.id} className="small">
              <span className="tag warn">{t('змінено')}</span> {e.label}
            </div>
          ))}
          {d.factsRemoved.map((e) => (
            <div key={e.id} className="small">
              <span className="tag bad">{t('видалено')}</span> {e.label}
            </div>
          ))}

          {d.remarks.length > 0 && <h3>{t('Зауваження експертів')}</h3>}
          {d.remarks.map((r) => (
            <div key={r.id} className="small">
              {RSTATUS[r.from]} → <b>{r.to === '' ? t('видалено') : RSTATUS[r.to]}</b> · {r.label}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
