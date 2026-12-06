import { useMemo, useRef, useState } from 'react';
import { api, fmtDate } from './api';
import type { Fact, ProjectView, Remark, RemarkStatus } from './types';
import { Msg, errText } from './ui';
import { extractPdfText } from './pdf';
import { RequestsPanel } from './Requests';
import type { Framework } from './types';
import { t } from './i18n';

const STATUS: [RemarkStatus, string][] = [
  ['open', t('Не усунуто')],
  ['progress', t('У роботі')],
  ['done', t('Усунуто')],
  ['dismissed', t('Не потребує дії')],
];
const STATUS_CLS: Record<RemarkStatus, string> = { open: 'bad', progress: 'warn', done: 'ok', dismissed: '' };
const SRC: Record<string, string> = { eg: t('ЕГ'), ger: t('ГЕР'), own: t('власне') };
const KIND: Record<string, string> = { weakness: t('слабкі сторони й рекомендації'), defect: t('обґрунтування ГЕР'), recommendation: t('рекомендація ГЕР'), own: '' };
const CRIT_TITLES: Record<number, string> = {
  1: t('Проєктування та цілі ОП'),
  2: t('Структура та зміст ОП'),
  3: t('Доступ до ОП та визнання результатів навчання'),
  4: t('Навчання і викладання'),
  5: t('Контрольні заходи, оцінювання, академічна доброчесність'),
  6: t('Людські ресурси'),
  7: t('Освітнє середовище та матеріальні ресурси'),
  8: t('Внутрішнє забезпечення якості'),
  9: t('Прозорість та публічність'),
  10: t('Навчання через дослідження'),
};

const today = () => new Date().toISOString().slice(0, 10);
const overdue = (r: Remark) => !!r.due && r.due < today() && (r.status === 'open' || r.status === 'progress');

interface Item {
  name: string;
  state: 'work' | 'ok' | 'err';
  text: string;
}

export function RemarksTab({ fw, view, onView }: { fw: Framework; view: ProjectView; onView: (v: ProjectView) => void }) {
  const p = view.project!;
  const ex = p.case.expert;
  const remarks = p.case.remarks ?? [];
  const facts = p.case.facts ?? [];
  const [items, setItems] = useState<Item[]>([]);
  const [err, setErr] = useState('');
  const [drag, setDrag] = useState(false);
  const [fStatus, setFStatus] = useState('active');
  const [fSrc, setFSrc] = useState('');
  const [adding, setAdding] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  const upload = async (files: File[]) => {
    setErr('');
    setItems(files.map((f) => ({ name: f.name, state: 'work', text: t('обробка…') })));
    const set = (i: number, it: Partial<Item>) => setItems((cur) => cur.map((x, k) => (k === i ? { ...x, ...it } : x)));
    for (let i = 0; i < files.length; i++) {
      const f = files[i];
      try {
        if (!f.name.toLowerCase().endsWith('.pdf')) throw new Error(t('Потрібен PDF-файл звіту ЕГ або висновку ГЕР з порталу НАЗЯВО.'));
        const text = await extractPdfText(f, (pg, total) => set(i, { text: t('читаю сторінку {1} з {2}…', pg, total) }));
        const res = await api.importExpert(f.name, text);
        onView(res.view);
        const s = res.summary;
        set(i, {
          state: 'ok',
          text: t('{1}: нових зауважень {2}, уже було {3}{4}', s.kind === 'eg' ? 'звіт ЕГ' : 'висновок ГЕР', s.added, s.existing, s.warning ? ' ⚠ ' + s.warning : ''),
        });
      } catch (e) {
        set(i, { state: 'err', text: errText(e) });
      }
    }
  };
  const pick = (fl: FileList | null) => {
    if (fl && fl.length) void upload([...fl]);
    if (input.current) input.current.value = '';
  };

  const shown = useMemo(
    () =>
      remarks.filter((r) => {
        if (fSrc && r.source !== fSrc) return false;
        if (fStatus === 'active') return r.status === 'open' || r.status === 'progress';
        return fStatus === '' || r.status === fStatus;
      }),
    [remarks, fStatus, fSrc],
  );
  const cnt = (s: RemarkStatus) => remarks.filter((r) => r.status === s).length;
  const late = remarks.filter(overdue).length;
  const crits = [...new Set(shown.map((r) => r.criterion))].sort((a, b) => a - b);
  const lowered = (ex.levels ?? []).filter((l) => l.eg && l.ger && l.eg !== l.ger && l.ger !== '—');

  return (
    <div className="page">
      <RequestsPanel fw={fw} view={view} onView={onView} />
      <div className="card">
        <h2>{t('Висновки експертів і план усунення зауважень')}</h2>
        <p className="small muted">
          
          {t('Після акредитації завантажте PDF звіту експертної групи (ЕГ) і експертного висновку ГЕР з порталу НАЗЯВО (потрібні PDF із текстом). Застосунок виділить рівні відповідності й зауваження, а ви призначите відповідальних, терміни й додасте підтвердження усунення (картки фактів з вкладки «Докази»). Файли обробляються на цьому ПК; у .akop переносяться лише результати розбору й ваш план.')}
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
            pick(e.dataTransfer.files);
          }}
        >
          <div>{t('Перетягніть PDF сюди або')}</div>
          <button className="primary" onClick={() => input.current?.click()}>
            
            {t('Вибрати PDF…')}
          </button>
          <input ref={input} type="file" multiple accept=".pdf" style={{ display: 'none' }} onChange={(e) => pick(e.target.files)} />
          <div className="small muted">{t('Можна обидва файли одразу. Повторне завантаження того самого документа нічого не дублює й не стирає ваших позначок.')}</div>
        </div>
        {items.length > 0 && (
          <ul className="small">
            {items.map((it, i) => (
              <li key={i}>
                {it.state === 'ok' ? '✓' : it.state === 'err' ? '✗' : '…'} {it.name} — {it.text}
              </li>
            ))}
          </ul>
        )}
        {err && <Msg kind="err">{err}</Msg>}
      </div>

      {(ex.egFile || ex.gerFile) && (
        <div className="card">
          <h3 style={{ marginTop: 0 }}>{t('Рішення й рівні відповідності')}</h3>
          {ex.egFile && (
            <div className="small">
              <b>{t('Експертна група')}</b>  {t('(візит')} {ex.egVisit || '—'}): {ex.egDecision || '—'}. <span className="muted">{t('Файл:')} {ex.egFile}</span>
            </div>
          )}
          {ex.gerFile && (
            <div className="small" style={{ marginTop: 4 }}>
              <b>{t('ГЕР')}</b>  {t('(висновок від')} {ex.gerDate || '—'}{t(', справа')} {ex.gerCase || '—'}; {ex.gerVotes || t('голосування —')}):{' '}
              <span className={/умовн|відмов/i.test(ex.gerDecision ?? '') ? 'tag warn' : 'tag'}>{ex.gerDecision || '—'}</span>{' '}
              <span className="muted">{t('Файл:')} {ex.gerFile}</span>
            </div>
          )}
          {(ex.levels ?? []).length > 0 && (
            <table className="tbl" style={{ marginTop: 8 }}>
              <thead>
                <tr>
                  <th>{t('Критерій')}</th>
                  <th>{t('ЕГ')}</th>
                  <th>{t('ГЕР')}</th>
                </tr>
              </thead>
              <tbody>
                {(ex.levels ?? []).map((l) => {
                  const down = !!l.eg && !!l.ger && l.eg !== l.ger && l.ger !== '—';
                  return (
                    <tr key={l.n}>
                      <td>
                        {l.n}. {CRIT_TITLES[l.n] ?? ''}
                      </td>
                      <td>{l.eg || '—'}</td>
                      <td>{down ? <span className="tag bad">{l.ger}  {t('(змінено)')}</span> : l.ger || '—'}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          )}
          {lowered.length > 0 && (
            <div className="small muted" style={{ marginTop: 6 }}>
              
              {t('ГЕР змінила рівень за критеріями:')} {lowered.map((l) => l.n).join(', ')}{t('. Саме тут найважливіше довести усунення зауважень.')}
            </div>
          )}
        </div>
      )}

      <div className="card">
        <div className="row" style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
          <h3 style={{ margin: 0 }}>{t('План усунення')}</h3>
          <span className="small muted">
            
            {t('усього')} {remarks.length}  {t('· усунуто')} {cnt('done')}  {t('· у роботі')} {cnt('progress')}  {t('· не усунуто')} {cnt('open')}
            {late > 0 && <span className="tag bad" style={{ marginLeft: 6 }}>{t('прострочено:')} {late}</span>}
          </span>
          <div className="grow" style={{ flex: 1 }} />
          <select value={fStatus} onChange={(e) => setFStatus(e.target.value)} aria-label={t('Фільтр за станом')}>
            <option value="active">{t('Потребують роботи')}</option>
            <option value="">{t('Усі')}</option>
            {STATUS.map(([k, t]) => (
              <option key={k} value={k}>
                {t}
              </option>
            ))}
          </select>
          <select value={fSrc} onChange={(e) => setFSrc(e.target.value)} aria-label={t('Фільтр за джерелом')}>
            <option value="">{t('Усі джерела')}</option>
            <option value="eg">{t('ЕГ')}</option>
            <option value="ger">{t('ГЕР')}</option>
            <option value="own">{t('Власні')}</option>
          </select>
          <button onClick={() => setAdding((a) => !a)}>{adding ? t('Скасувати') : t('+ Своє зауваження')}</button>
          <a className="btnlink" href="/api/remarks/report" download>
            
            {t('Звіт (Word)')}
          </a>
        </div>
        {adding && (
          <AddRemark
            onDone={(v) => {
              onView(v);
              setAdding(false);
            }}
          />
        )}
      </div>

      {remarks.length === 0 && <div className="muted small">{t('Зауважень поки немає — завантажте звіт ЕГ або висновок ГЕР.')}</div>}
      {remarks.length > 0 && shown.length === 0 && <div className="muted small">{t('За цим фільтром нічого немає.')}</div>}
      {crits.map((n) => (
        <div key={n} className="card">
          <h3 style={{ marginTop: 0 }}>
            
            {t('Критерій')} {n}. {CRIT_TITLES[n] ?? ''}
            {(() => {
              const l = (ex.levels ?? []).find((x) => x.n === n);
              return l && (l.eg || l.ger) ? <span className="small muted">  {t('· ЕГ:')} {l.eg || '—'}{t(', ГЕР:')} {l.ger || '—'}</span> : null;
            })()}
          </h3>
          {shown
            .filter((r) => r.criterion === n)
            .sort((a, b) => (a.sub ?? '').localeCompare(b.sub ?? '', 'uk', { numeric: true }))
            .map((r) => (
              <RemarkCard key={r.id + (r.updatedAt ?? '')} r={r} view={view} facts={facts} onView={onView} />
            ))}
        </div>
      ))}
    </div>
  );
}

function AddRemark({ onDone }: { onDone: (v: ProjectView) => void }) {
  const [crit, setCrit] = useState(1);
  const [sub, setSub] = useState('');
  const [text, setText] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    setErr('');
    try {
      onDone(await api.addRemark({ criterion: crit, sub: sub.trim(), text }));
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div style={{ marginTop: 10 }}>
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        <select value={crit} onChange={(e) => setCrit(Number(e.target.value))} aria-label={t('Критерій')}>
          {Object.keys(CRIT_TITLES).map((k) => (
            <option key={k} value={k}>
              
              {t('Критерій')} {k}
            </option>
          ))}
        </select>
        <input value={sub} onChange={(e) => setSub(e.target.value)} placeholder={t('Підкритерій, напр. 2.4 (необов’язково)')} style={{ width: 260 }} />
      </div>
      <textarea value={text} onChange={(e) => setText(e.target.value)} rows={3} style={{ width: '100%', marginTop: 8 }} placeholder={t('Що потрібно виправити чи довести')} />
      <div style={{ marginTop: 6 }}>
        <button className="primary" disabled={busy || !text.trim()} onClick={() => void save()}>
          
          {t('Додати')}
        </button>
      </div>
      {err && <Msg kind="err">{err}</Msg>}
    </div>
  );
}

function RemarkCard({ r, view, facts, onView }: { r: Remark; view: ProjectView; facts: Fact[]; onView: (v: ProjectView) => void }) {
  const p = view.project!;
  const [owner, setOwner] = useState(r.owner ?? '');
  const [due, setDue] = useState(r.due ?? '');
  const [action, setAction] = useState(r.action ?? '');
  const [full, setFull] = useState(false);
  const [err, setErr] = useState('');
  const ids = r.factIds ?? [];
  const attached = ids.map((id) => facts.find((f) => f.id === id)).filter((f): f is Fact => !!f);
  const free = facts.filter((f) => !ids.includes(f.id));
  const evTitle = (id: string) => (p.case.evidence ?? []).find((e) => e.id === id)?.title ?? '—';

  const save = async (patch: Parameters<typeof api.updateRemark>[1]) => {
    setErr('');
    try {
      onView(await api.updateRemark(r.id, patch));
    } catch (e) {
      setErr(errText(e));
    }
  };
  const long = r.text.length > 420;
  return (
    <div className={`rm ${r.status}`}>
      <div className="rm-head">
        <span className="tag">{SRC[r.source]}</span>
        {r.sub && <span className="tag">{t('п.')} {r.sub}</span>}
        {KIND[r.kind] && <span className="small muted">{KIND[r.kind]}</span>}
        {r.page ? <span className="small muted">{t('с.')} {r.page}</span> : null}
        {overdue(r) && <span className="tag bad">{t('прострочено')}</span>}
        <div style={{ flex: 1 }} />
        <select
          className={`st ${STATUS_CLS[r.status]}`}
          value={r.status}
          onChange={(e) => void save({ status: e.target.value })}
          aria-label={t('Стан усунення')}
        >
          {STATUS.map(([k, t]) => (
            <option key={k} value={k}>
              {t}
            </option>
          ))}
        </select>
      </div>
      <div className="rm-text">
        {long && !full ? r.text.slice(0, 420) + '… ' : r.text}
        {long && (
          <button className="linkbtn" onClick={() => setFull((f) => !f)}>
            {full ? t('згорнути') : t('повністю')}
          </button>
        )}
      </div>
      <div className="rm-grid">
        <label>
          
          {t('Відповідальний')}
          <input value={owner} onChange={(e) => setOwner(e.target.value)} onBlur={() => owner !== (r.owner ?? '') && void save({ owner })} />
        </label>
        <label>
          
          {t('Термін')}
          <input type="date" value={due} onChange={(e) => setDue(e.target.value)} onBlur={() => due !== (r.due ?? '') && void save({ due })} />
        </label>
      </div>
      <label className="rm-act">
        
        {t('Що зроблено')}
        <textarea
          rows={2}
          value={action}
          onChange={(e) => setAction(e.target.value)}
          onBlur={() => action !== (r.action ?? '') && void save({ action })}
          placeholder={t('Які зміни внесено, яким документом це підтверджується')}
        />
      </label>
      <div className="small">
        <b>{t('Підтвердження усунення')}</b>
        {attached.length === 0 && <span className="muted">  {t('— не додано')}</span>}
        {attached.map((f) => (
          <div key={f.id} className="rm-fact">
            <span>
              {f.claim} <span className="muted">— {evTitle(f.evidence)}{f.locator ? `, ${f.locator}` : ''}  {t('(поле')} {f.answer})</span>
              {f.verified && <span className="tag ok" style={{ marginLeft: 6 }}>{t('перевірено')}</span>}
            </span>
            <button className="linkbtn" onClick={() => void save({ factIds: ids.filter((x) => x !== f.id) })}>
              
              {t('відкріпити')}
            </button>
          </div>
        ))}
        {free.length > 0 && (
          <select
            value=""
            onChange={(e) => e.target.value && void save({ factIds: [...ids, e.target.value] })}
            aria-label={t('Додати підтвердження')}
            style={{ marginTop: 4, maxWidth: '100%' }}
          >
            <option value="">{t('+ Додати картку факту…')}</option>
            {free.map((f) => (
              <option key={f.id} value={f.id}>
                {f.claim.slice(0, 90)} · {evTitle(f.evidence).slice(0, 30)}
              </option>
            ))}
          </select>
        )}
        {facts.length === 0 && <div className="muted">{t('Картки фактів створюються на вкладці «Докази» або під полем у «Заповненні».')}</div>}
      </div>
      {r.updatedAt && <div className="small muted">{t('Змінено:')} {fmtDate(r.updatedAt)}</div>}
      {err && <Msg kind="err">{err}</Msg>}
      <div style={{ textAlign: 'right' }}>
        <button
          className="linkbtn"
          onClick={() => {
            if (window.confirm(t('Видалити зауваження? Імпортоване зауваження повернеться після повторного завантаження PDF.'))) {
              api.deleteRemark(r.id).then(onView).catch((e) => setErr(errText(e)));
            }
          }}
        >
          
          {t('видалити')}
        </button>
      </div>
    </div>
  );
}
