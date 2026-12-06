import { useMemo, useState } from 'react';
import { api } from './api';
import type { AnswerUpdate, Framework, ProjectView } from './types';
import type { Tab } from './nav';
import { Msg, useAction } from './ui';
import type { Score } from './types';
import { CommentItem, CommentsPanel, useComments } from './Comments';
import { useCan, useMe } from './me';
import { t } from './i18n';

interface Props {
  fw: Framework;
  view: ProjectView;
  onUpdate: (u: AnswerUpdate) => void;
  onView: (v: ProjectView) => void;
  onGo: (t: Tab, field?: string) => void;
}

type Filter = 'check' | 'open' | 'verified' | 'all';

/** Аудит: перевірка полів, зауваження за критичністю, верифікація. */
export function AuditTab({ fw, view, onUpdate, onView, onGo }: Props) {
  const me = useMe();
  const can = useCan();
  const act = useAction();
  const { list, reload } = useComments('');
  const [filter, setFilter] = useState<Filter>('check');
  const [sel, setSel] = useState('');
  const level = view.project!.program.level;
  const canVerify = can('POST /api/answers/{code}/verify') && me.state === 'INTERNAL_AUDIT';
  const fields = useMemo(() => fw.nodes.filter((n) => n.kind === 'FIELD' && (level === 'PhD' || !n.phdOnly)), [fw, level]);

  const openBy = new Map<string, number>();
  const critBy = new Map<string, number>();
  list.forEach((c) => {
    if (c.status === 'OPEN' && c.kind !== 'COMMENT') {
      openBy.set(c.code, (openBy.get(c.code) ?? 0) + 1);
      if (c.severity === 'CRITICAL') critBy.set(c.code, (critBy.get(c.code) ?? 0) + 1);
    }
  });
  const totalOpen = [...openBy.values()].reduce((a, b) => a + b, 0);
  const totalCrit = [...critBy.values()].reduce((a, b) => a + b, 0);
  const verified = fields.filter((f) => view.answers?.[f.code]?.verified).length;

  const rows = fields.filter((f) => {
    const a = view.answers?.[f.code];
    if (!a || a.hidden) return false;
    switch (filter) {
      case 'check': return a.status.ready && !a.verified;
      case 'open': return (openBy.get(f.code) ?? 0) > 0;
      case 'verified': return !!a.verified;
      default: return true;
    }
  });

  const refreshView = async () => {
    await reload();
    onView(await api.project());
  };
  const verify = (code: string, on: boolean) =>
    act.run(async () => {
      onUpdate(await api.verify(code, on));
      await reload();
    });

  const f = sel ? fields.find((x) => x.code === sel) : undefined;
  const a = f ? view.answers?.[f.code] : undefined;
  const p = view.project!;
  const links = new Set((p.case.links ?? []).filter((l) => l.answer === sel).map((l) => l.evidence));
  const evs = (p.case.evidence ?? []).filter((e) => links.has(e.id));

  return (
    <div className="layout">
      <div className="side">
        <div className="card" style={{ marginBottom: 8 }}>
          <div className="small">{t('Верифіковано:')} <b>{verified}</b>  {t('з')} {fields.length}</div>
          <div className="small">{t('Відкритих зауважень:')} <b>{totalOpen}</b>{totalCrit > 0 && <span className="tag bad" style={{ marginLeft: 6 }}>{t('критичних:')} {totalCrit}</span>}</div>
          {me.state !== 'INTERNAL_AUDIT' && me.role === 'AUDITOR' && <div className="small muted" style={{ marginTop: 4 }}>{t('Верифікація й нові зауваження відкриті у стані «Внутрішня перевірка».')}</div>}
        </div>
        <select value={filter} onChange={(e) => setFilter(e.target.value as Filter)} style={{ width: '100%', marginBottom: 8 }}>
          <option value="check">{t('До перевірки (передані, не верифіковані)')}</option>
          <option value="open">{t('Із відкритими зауваженнями')}</option>
          <option value="verified">{t('Верифіковані')}</option>
          <option value="all">{t('Усі поля')}</option>
        </select>
        {rows.length === 0 && <div className="small muted" style={{ padding: 6 }}>{t('Немає полів за цим фільтром.')}</div>}
        {rows.map((x) => {
          const xa = view.answers![x.code];
          return (
            <div key={x.code} className={`fld ${sel === x.code ? 'on' : ''}`} style={{ paddingLeft: 8 }} onClick={() => setSel(x.code)} title={x.title}>
              <span className={`dot ${xa.verified ? 'ready' : xa.status.ready ? 'fill' : ''}`} />
              <span className="grow">{x.code} {x.title}</span>
              {(critBy.get(x.code) ?? 0) > 0 ? <span className="tag bad">{openBy.get(x.code)}</span> : (openBy.get(x.code) ?? 0) > 0 ? <span className="tag warn">{openBy.get(x.code)}</span> : null}
            </div>
          );
        })}
      </div>
      <div className="main">
        {!f || !a ? (
          <div className="muted">{t('Оберіть поле зліва. Тут видно текст, докази й зауваження до нього')}{canVerify ? t('; можна верифікувати поле або додати зауваження') : ''}.</div>
        ) : (
          <div className="card">
            <h2>{f.code}. {f.title}</h2>
            <div className="row small muted" style={{ marginBottom: 6 }}>
              {a.verified ? <span className="tag ok">{t('верифіковано')}</span> : a.status.ready ? <span className="tag">{t('передано на перевірку')}</span> : <span className="tag warn">{t('не передано')}</span>}
              {a.assignee && <span>{t('Відповідальний:')} {a.assignee}</span>}
              <span>{a.status.length}{a.status.limit ? ` / ${a.status.limit}` : ''}  {t('символів')}</span>
            </div>
            <div className="df-text">{a.text || <span className="muted">{t('Текст порожній.')}</span>}</div>
            <h3>{t('Докази')}</h3>
            {evs.length === 0 ? <div className="small muted">{t('Доказів не прив’язано.')}</div> : evs.map((e) => (
              <div key={e.id} className="ev small">
                {e.kind === 'FILE' ? <a href={`/api/evidence/${e.id}/file`} target="_blank" rel="noreferrer">{e.title}</a> : <a href={e.url} target="_blank" rel="noreferrer">{e.title}</a>}
                {e.validUntil && <span className="muted">  {t('· чинний до')} {e.validUntil}</span>}
              </div>
            ))}
            {canVerify && (
              <div className="row" style={{ margin: '10px 0' }}>
                {a.verified ? (
                  <button disabled={act.busy} onClick={() => void verify(f.code, false)}>{t('Зняти верифікацію')}</button>
                ) : (
                  <button className="primary" disabled={act.busy || !a.status.ready || (openBy.get(f.code) ?? 0) > 0} onClick={() => void verify(f.code, true)}
                    title={!a.status.ready ? t('Текст ще не передано на перевірку') : (openBy.get(f.code) ?? 0) > 0 ? t('Спершу закрийте або залиште відкритим зауваження: з ними поле верифікувати не можна') : ''}>
                    
                    {t('Верифікувати поле')}
                  </button>
                )}
                {!a.verified && (openBy.get(f.code) ?? 0) > 0 && <span className="small muted">{t('є відкриті зауваження')}</span>}
              </div>
            )}
            {act.error && <Msg kind="err">{act.error}</Msg>}
            <CommentsPanel code={f.code} onChanged={() => void refreshView()} />
            <div style={{ marginTop: 8 }}><button onClick={() => onGo('fill', f.code)}>{t('Відкрити в «Заповненні»')}</button></div>
          </div>
        )}
        {!f && <Scores fw={fw} view={view} onView={onView} />}
        {!f && list.filter((c) => c.status === 'OPEN' && c.kind !== 'COMMENT').slice(0, 8).map((c) => (
          <div key={c.id} style={{ marginTop: 8 }}>
            <div className="small muted">{t('Поле')} {c.code}</div>
            <CommentItem c={c} onChanged={() => void refreshView()} />
          </div>
        ))}
      </div>
    </div>
  );
}

const RISK: Record<string, string> = { '': '—', LOW: t('низький'), MEDIUM: t('потребує покращення'), CRITICAL: t('критичний') };
const RISK_CLS: Record<string, string> = { LOW: 'ok', MEDIUM: 'warn', CRITICAL: 'bad' };

/** Оцінка відповідності критеріїв (розділів) за результатами внутрішнього аудиту. */
function Scores({ fw, view, onView }: { fw: Framework; view: ProjectView; onView: (v: ProjectView) => void }) {
  const me = useMe();
  const can = useCan();
  const act = useAction();
  const p = view.project!;
  const scores = new Map<string, Score>((p.case.scores ?? []).map((x) => [x.section, x]));
  const open = ['INTERNAL_AUDIT', 'REVISION_REQUIRED', 'APPROVAL_PENDING'].includes(me.state ?? '');
  const editable = can('PUT /api/scores/{section}') && open;
  const level = p.program.level;
  const sections = fw.nodes.filter((n) => n.kind === 'SECTION' && (level === 'PhD' || !n.phdOnly));
  const [draft, setDraft] = useState<Record<string, { level: string; risk: string; note: string }>>({});
  const cur = (code: string) => draft[code] ?? { level: scores.get(code)?.level ?? '', risk: scores.get(code)?.risk ?? '', note: scores.get(code)?.note ?? '' };
  const upd = (code: string, patch: Partial<{ level: string; risk: string; note: string }>) => setDraft({ ...draft, [code]: { ...cur(code), ...patch } });
  const auditors = (p.case.auditors ?? []).filter((a) => !a.removed);

  return (
    <div className="card">
      <h2>{t('Оцінки критеріїв')}</h2>
      <div className="small muted" style={{ marginBottom: 6 }}>
        
        {t('Підсумок аудиту за кожним критерієм: рівень відповідності (A — найвищий … F — найнижчий) та індикатор ризику. Вони потраплять у файл «Матриця» на вкладці «Перенесення».')}
        {auditors.length > 0 && <>  {t('Призначені аудитори:')} {auditors.map((a) => a.name).join(', ')}.</>}
        {!open && <>  {t('Оцінки виставляються під час внутрішнього аудиту.')}</>}
      </div>
      {act.error && <Msg kind="err">{act.error}</Msg>}
      <table className="tbl">
        <thead><tr><th>{t('Критерій')}</th><th>{t('Рівень')}</th><th>{t('Ризик')}</th><th>{t('Коментар')}</th><th /></tr></thead>
        <tbody>
          {sections.map((n) => {
            const sc = scores.get(n.code);
            const d = cur(n.code);
            const dirty = !!draft[n.code];
            return (
              <tr key={n.code}>
                <td>{n.code}. {n.title}{sc?.by && <div className="small muted">{sc.by}, {sc.at.slice(0, 10)}</div>}</td>
                <td>{editable ? (
                  <select value={d.level} onChange={(e) => upd(n.code, { level: e.target.value })}>
                    <option value="">—</option>{['A', 'B', 'C', 'D', 'E', 'F'].map((l) => <option key={l}>{l}</option>)}
                  </select>
                ) : <span className="lvl">{sc?.level || '—'}</span>}</td>
                <td>{editable ? (
                  <select value={d.risk} onChange={(e) => upd(n.code, { risk: e.target.value })}>
                    {Object.entries(RISK).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                  </select>
                ) : sc?.risk ? <span className={`tag ${RISK_CLS[sc.risk]}`}>{RISK[sc.risk]}</span> : '—'}</td>
                <td>{editable ? <input style={{ width: '100%' }} value={d.note} onChange={(e) => upd(n.code, { note: e.target.value })} /> : (sc?.note ?? '')}</td>
                <td>{editable && dirty && (
                  <button className="primary" disabled={act.busy} onClick={() => void act.run(async () => {
                    onView(await api.putScore(n.code, d));
                    const { [n.code]: _drop, ...rest } = draft;
                    setDraft(rest);
                  })}>{t('Зберегти')}</button>
                )}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
