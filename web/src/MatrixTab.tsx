import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from './api';
import type { Component, MatrixCandidate, MatrixView, Severity } from './types';
import { Msg, errText } from './ui';
import { t } from './i18n';

const SEV: Record<Severity, string> = { blocker: 'bad', warning: 'warn', info: '' };
const SEV_L: Record<Severity, string> = { blocker: t('помилка'), warning: t('увага'), info: t('довідка') };

interface Pending {
  name: string;
  body: Blob | string;
  candidates: MatrixCandidate[];
  tables: number;
  pick: number;
}

function Importer({ onDone, onCancel }: { onDone: (v: MatrixView, w: string[]) => void; onCancel?: () => void }) {
  const [pend, setPend] = useState<Pending | null>(null);
  const [paste, setPaste] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [drag, setDrag] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  const parse = async (name: string, body: Blob | string) => {
    setErr('');
    setBusy(true);
    try {
      const r = await api.matrixParse(name, body);
      if (r.candidates.length === 0) {
        setPend(null);
        setErr(
          t('Матрицю не знайдено (таблиць у файлі: {1}). Потрібна таблиця із заголовком «ПРН 1, ПРН 2, ПРН 3…» (не менше трьох стовпців) і рядками компонентів. Якщо таблиця в Word складна, скопіюйте її й вставте нижче.', r.tables),
        );
        return;
      }
      setPend({ name, body, candidates: r.candidates, tables: r.tables, pick: r.candidates[0].index });
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const pickFile = (fl: FileList | null) => {
    const f = fl?.[0];
    if (input.current) input.current.value = '';
    if (f) void parse(f.name, f);
  };

  const save = async () => {
    if (!pend) return;
    setBusy(true);
    setErr('');
    try {
      const r = await api.matrixImport(pend.name, pend.body, pend.pick);
      onDone(r.view, r.warnings);
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card">
      <h3 style={{ marginTop: 0 }}>{t('Імпорт матриці')}</h3>
      <p className="small muted">
        
        {t('Потрібна таблиця «Матриця забезпечення програмних результатів навчання відповідними компонентами ОП» з документа ОП: у рядках — компоненти (код, назва, за потреби кредити), у стовпцях — ПРН. Будь-який знак у клітинці (+, х, 1) означає зв’язок; прочерк і порожня клітинка — ні. Рядки «Вибіркові компоненти» й коди ВК/ВБ позначають вибіркові.')}
      </p>
      <div
        className={`drop ${drag ? 'on' : ''}`}
        onDragOver={(e) => {
          e.preventDefault();
          setDrag(true);
        }}
        onDragLeave={() => setDrag(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDrag(false);
          pickFile(e.dataTransfer.files);
        }}
      >
        <div>{t('Перетягніть файл .docx (ОП), .csv, .tsv або .txt, або')}</div>
        <button className="primary" disabled={busy} onClick={() => input.current?.click()}>
          
          {t('Вибрати файл…')}
        </button>
        <input ref={input} type="file" accept=".docx,.csv,.tsv,.txt" style={{ display: 'none' }} onChange={(e) => pickFile(e.target.files)} />
      </div>
      <details>
        <summary className="small">{t('Або вставте таблицю, скопійовану з Word чи Excel')}</summary>
        <textarea rows={6} value={paste} onChange={(e) => setPaste(e.target.value)} placeholder={t('Заголовок із ПРН 1, ПРН 2… і рядки компонентів')} />
        <button disabled={busy || !paste.trim()} onClick={() => void parse(t('вставлено.txt'), paste)}>
          
          {t('Розібрати вставлене')}
        </button>
      </details>
      {err && <Msg kind="err">{err}</Msg>}
      {pend && (
        <div style={{ marginTop: 10 }}>
          <b>{t('Знайдено таблиць, схожих на матрицю:')} {pend.candidates.length}</b>
          {pend.candidates.map((c) => (
            <label key={c.index} className={`mx-cand ${pend.pick === c.index ? 'on' : ''}`}>
              <input type="radio" checked={pend.pick === c.index} onChange={() => setPend({ ...pend, pick: c.index })} />{' '}
              
              {t('Таблиця №')}{c.index + 1}: {c.components}  {t('компонентів,')} {c.outcomes}  {t('ПРН,')} {c.links}  {t('зв’язків')}
              {c.transposed && t(' (ПРН були в рядках — таблицю повернуто)')}
              <div className="small muted">
                {c.sample.map((s, i) => (
                  <div key={i}>{s}</div>
                ))}
                {c.warnings.map((w, i) => (
                  <div key={i} className="mx-warn">
                    ⚠ {w}
                  </div>
                ))}
              </div>
            </label>
          ))}
          <div className="row" style={{ marginTop: 8 }}>
            <button className="primary" disabled={busy} onClick={() => void save()}>
              
              {t('Імпортувати вибрану')}
            </button>
            {onCancel && <button onClick={onCancel}>{t('Скасувати')}</button>}
          </div>
        </div>
      )}
      {!pend && onCancel && (
        <div style={{ marginTop: 8 }}>
          <button onClick={onCancel}>{t('Скасувати')}</button>
        </div>
      )}
    </div>
  );
}

function cellState(c: Component, o: string): '' | 'ok' | 'miss' | 'extra' {
  const planned = (c.planned ?? []).includes(o);
  if (!c.scanned) return planned ? 'ok' : '';
  const declared = (c.declared ?? []).includes(o);
  if (planned && declared) return 'ok';
  if (planned) return 'miss';
  if (declared) return 'extra';
  return '';
}

export function MatrixTab() {
  const [v, setV] = useState<MatrixView | null>(null);
  const [err, setErr] = useState('');
  const [info, setInfo] = useState('');
  const [busy, setBusy] = useState(false);
  const [replace, setReplace] = useState(false);
  const [only, setOnly] = useState(false);

  const load = useCallback(async () => {
    try {
      setV(await api.matrix());
    } catch (e) {
      setErr(errText(e));
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  if (!v) return <div className="page">{err ? <Msg kind="err">{err}</Msg> : <span className="muted">{t('Завантаження…')}</span>}</div>;
  const comps = v.matrix.components ?? [];
  const outs = v.matrix.outcomes ?? [];

  if (comps.length === 0 || replace) {
    return (
      <div className="page">
        {comps.length === 0 && (
          <div className="card">
            <h2>{t('Матриця ПРН — компоненти — РПНД')}</h2>
            <p className="small muted">
              
              {t('Застосунок звіряє матрицю з ОП із програмами навчальних дисциплін (РПНД): які ПРН позначено в матриці, а які названо в самих РПНД, чи кожен ПРН забезпечено, чи немає російськомовної літератури, чи достатньо вибіркових кредитів. Усе локально, без моделі. РПНД беруться з вкладки «Джерела ОП».')}
            </p>
          </div>
        )}
        <Importer
          onCancel={comps.length ? () => setReplace(false) : undefined}
          onDone={(nv, w) => {
            setV(nv);
            setReplace(false);
            setInfo(t('Матрицю імпортовано: {1} компонентів, {2} ПРН.{3}', nv.report.components, nv.report.outcomes, w.length ? ' Зауваження до розбору: ' + w.join('; ') : ''));
          }}
        />
      </div>
    );
  }

  const run = async <T,>(fn: () => Promise<T>, after?: (r: T) => void) => {
    setErr('');
    setInfo('');
    setBusy(true);
    try {
      const r = await fn();
      after?.(r);
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const update = (code: string, o: Parameters<typeof api.matrixUpdate>[1]) => run(() => api.matrixUpdate(code, o), setV);
  const rep = v.report;
  const findings = rep.findings.filter((f) => (only ? f.severity !== 'info' : true));
  const noDocs = v.docs.length === 0;

  return (
    <div className="page wide">
      <div className="card">
        <div className="row">
          <h2 style={{ margin: 0 }}>{t('Матриця ПРН — компоненти — РПНД')}</h2>
          <div className="grow" />
          <button disabled={busy || noDocs} onClick={() => void run(api.matrixScan, (r) => {
            setV(r.view);
            setInfo(
              t('Прочитано РПНД: {1}.', r.scanned) +
                (r.multi.length ? t(' Не схожі на РПНД одного компонента (згадують багато компонентів): {1}.', r.multi.join(', ')) : '') +
                (r.unmatched.length ? t(' Не зіставлено з жодним компонентом: {1}.', r.unmatched.join(', ')) : ''),
            );
          })}
            title={noDocs ? t('Спершу завантажте РПНД у «Джерела ОП»') : ''}
          >
            
            {t('Прочитати РПНД')}
          </button>
          <button onClick={() => setReplace(true)}>{t('Замінити матрицю')}</button>
          <button
            className="danger"
            disabled={busy}
            onClick={() => window.confirm(t('Прибрати матрицю з проєкту? Файли в «Джерелах ОП» залишаться.')) && void run(api.matrixDelete, setV)}
          >
            
            {t('Видалити')}
          </button>
        </div>
        <div className="small muted" style={{ marginTop: 4 }}>
          
          {t('Джерело:')} {v.matrix.source || '—'}  {t('· компонентів')} {rep.components}  {t('· ПРН')} {rep.outcomes}  {t('· РПНД прочитано')} {rep.scanned}  {t('· кредитів у переліку')}{' '}
          {rep.totalCredits || '—'}
          {rep.totalCredits > 0 && t(', вибіркових {1}%', Math.round((rep.electiveCredits / rep.totalCredits) * 100))}
        </div>
        {noDocs && <Msg kind="info">{t('Щоб звірити матрицю з РПНД, завантажте файли РПНД (docx, PDF з текстом) на вкладці «Джерела ОП», потім натисніть «Прочитати РПНД».')}</Msg>}
        {err && <Msg kind="err">{err}</Msg>}
        {info && <Msg kind="ok">{info}</Msg>}
      </div>

      <div className="card">
        <div className="row">
          <h3 style={{ margin: 0 }}>{t('Знахідки (')}{findings.length})</h3>
          <div className="grow" />
          <label className="small">
            <input type="checkbox" checked={only} onChange={(e) => setOnly(e.target.checked)} />  {t('без довідкових')}
          </label>
        </div>
        {findings.length === 0 && <Msg kind="ok">{t('Розбіжностей не виявлено.')}</Msg>}
        {findings.map((f, i) => (
          <div className="rd-row" key={i}>
            <span className={`tag ${SEV[f.severity]}`} style={{ alignSelf: 'flex-start' }}>
              {SEV_L[f.severity]}
            </span>
            <div className="grow">{f.message}</div>
          </div>
        ))}
        <p className="small muted">
          
          {t('Частка вибіркових кредитів перевіряється за вимогою закону про не менше 25 %; звіряйте з чинною редакцією. Прочитані з РПНД номери ПРН можна виправити вручну в таблиці нижче.')}
        </p>
      </div>

      <div className="card">
        <h3 style={{ marginTop: 0 }}>{t('Матриця')}</h3>
        <div className="small" style={{ marginBottom: 6 }}>
          <span className="mx-c ok">●</span>  {t('збігається (матриця і РПНД) ·')} <span className="mx-c miss">!</span>  {t('у матриці є, в РПНД немає ·')}{' '}
          <span className="mx-c extra">?</span>  {t('в РПНД є, в матриці немає · порожній стовпчик у заголовку — ПРН не забезпечено')}
        </div>
        <div className="mx-wrap">
          <table className="mx">
            <thead>
              <tr>
                <th className="mx-l">{t('Компонент')}</th>
                {outs.map((o) => {
                  const cov = rep.coverage.find((x) => x.outcome === o);
                  return (
                    <th key={o} className={cov && cov.count === 0 ? 'mx-zero' : ''} title={cov ? t('Забезпечують: {1}', cov.by.join(', ') || 'ніхто') : ''}>
                      {o}
                    </th>
                  );
                })}
              </tr>
            </thead>
            <tbody>
              {comps.map((c) => (
                <tr key={c.code}>
                  <td className="mx-l" title={c.name}>
                    <b>{c.code}</b> {c.name}
                    {c.elective && <span className="tag">  {t('вибірковий')}</span>}
                  </td>
                  {outs.map((o) => {
                    const st = cellState(c, o);
                    return (
                      <td key={o} className={`mx-c ${st}`}>
                        {st === 'ok' ? '●' : st === 'miss' ? '!' : st === 'extra' ? '?' : ''}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="card">
        <h3 style={{ marginTop: 0 }}>{t('Компоненти й РПНД')}</h3>
        <div className="mx-wrap">
          <table className="tbl">
            <thead>
              <tr>
                <th>{t('Компонент')}</th>
                <th>{t('Кредити')}</th>
                <th>{t('Вибірковий')}</th>
                <th>{t('Файл РПНД')}</th>
                <th>{t('ПРН за матрицею')}</th>
                <th>{t('ПРН в РПНД')}</th>
              </tr>
            </thead>
            <tbody>
              {comps.map((c) => (
                <tr key={c.code}>
                  <td>
                    <b>{c.code}</b> {c.name}
                    {(c.ruLit ?? 0) > 0 && (
                      <div className="small mx-warn" title={c.ruSample}>
                        
                        {t('⚠ російськомовних джерел:')} {c.ruLit}
                      </div>
                    )}
                  </td>
                  <td>
                    <input
                      type="number"
                      min={0}
                      max={240}
                      step={0.5}
                      style={{ width: 70 }}
                      defaultValue={c.credits ?? ''}
                      key={`${c.code}-${c.credits ?? ''}`}
                      onBlur={(e) => {
                        const n = e.target.value === '' ? 0 : Number(e.target.value);
                        if (n !== (c.credits ?? 0)) void update(c.code, { credits: n });
                      }}
                    />
                  </td>
                  <td>
                    <input type="checkbox" checked={!!c.elective} onChange={(e) => void update(c.code, { elective: e.target.checked })} />
                  </td>
                  <td>
                    <select value={c.docId ?? ''} onChange={(e) => void update(c.code, { docId: e.target.value })} style={{ maxWidth: 200 }}>
                      <option value="">{t('— не призначено —')}</option>
                      {c.docId && !v.docs.some((d) => d.id === c.docId) && <option value={c.docId}>{c.docName ?? c.docId}  {t('(немає на цьому ПК)')}</option>}
                      {v.docs.map((d) => (
                        <option key={d.id} value={d.id}>
                          {d.name}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td className="small">{(c.planned ?? []).join(', ') || '—'}</td>
                  <td>
                    <input
                      style={{ width: 120 }}
                      placeholder={c.scanned ? '' : t('не прочитано')}
                      defaultValue={c.scanned ? (c.declared ?? []).join(', ') : ''}
                      key={`${c.code}-${(c.declared ?? []).join(',')}-${c.scanned ? 1 : 0}`}
                      onBlur={(e) => {
                        const cur = c.scanned ? (c.declared ?? []).join(', ') : '';
                        if (e.target.value.trim() !== cur) void update(c.code, { declared: e.target.value });
                      }}
                    />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
