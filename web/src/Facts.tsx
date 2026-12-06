import { useRef, useState } from 'react';
import { api } from './api';
import { aiActions, useFieldAi } from './aiStore';
import type { Evidence, Fact, FNode, ProjectView, Verdict } from './types';
import { Msg, useAction } from './ui';
import { t, q } from './i18n';

export const EVIDENCE_ACCEPT = '.pdf,.jpg,.jpeg,.png,.docx,.doc,.odt,.txt,.xlsx,.xls,.ods,.csv,.pptx';
export const EVIDENCE_HINT = t('PDF, JPG/PNG, DOCX/DOC/ODT, XLSX/XLS/ODS/CSV, PPTX, TXT. Найкраще — PDF із текстовим шаром: його можна перевіряти автоматично.');

const VERDICT: Record<Verdict, { icon: string; label: string; cls: string }> = {
  SUPPORTS: { icon: '✓', label: t('документ підтверджує'), cls: 'ok' },
  PARTIAL: { icon: '◐', label: t('частково / перевірте вручну'), cls: 'warn' },
  NOT_FOUND: { icon: '✗', label: t('у документі не знайдено'), cls: 'bad' },
  CONTRADICTS: { icon: '⚠', label: t('документ суперечить твердженню'), cls: 'bad' },
};

export const isExpired = (e: Evidence): boolean => !!e.validUntil && e.validUntil < new Date().toISOString().slice(0, 10);

const ext = (e: Evidence): string => (e.file ?? '').toLowerCase().replace(/^.*\./, '.');
/** Файли, з яких можна автоматично прочитати текст. */
const checkable = (e: Evidence): boolean => e.kind === 'FILE' && ['.pdf', '.docx', '.txt', '.csv'].includes(ext(e));

/** Блок «Докази й факти» у редакторі поля. */
export function EvidenceBlock({ node, view, onView }: { node: FNode; view: ProjectView; onView: (v: ProjectView) => void }) {
  const p = view.project!;
  const linkIds = new Set((p.case.links ?? []).filter((l) => l.answer === node.code).map((l) => l.evidence));
  const evs = (p.case.evidence ?? []).filter((e) => linkIds.has(e.id));
  const facts = (p.case.facts ?? []).filter((f) => f.answer === node.code);
  const act = useAction();
  const fileRef = useRef<HTMLInputElement>(null);
  const [title, setTitle] = useState('');
  const [validUntil, setValidUntil] = useState('');
  const [url, setUrl] = useState('');
  const [adding, setAdding] = useState(false);

  const addFile = () =>
    act.run(async () => {
      const f = fileRef.current?.files?.[0];
      if (!f) throw new Error(t('Оберіть файл'));
      const fd = new FormData();
      fd.append('file', f);
      fd.append('title', title);
      fd.append('code', node.code);
      fd.append('validUntil', validUntil);
      onView(await api.addEvidenceFile(fd));
      if (fileRef.current) fileRef.current.value = '';
      setTitle('');
      setValidUntil('');
    });
  const addUrl = () =>
    act.run(async () => {
      onView(await api.addEvidenceUrl({ title: title || url, url, code: node.code }));
      setUrl('');
      setTitle('');
    });

  return (
    <>
      <h3>{t('Докази й факти')}</h3>
      {evs.length === 0 && <div className="small muted">{t('Доказів ще немає. Додайте файл або посилання нижче.')}</div>}
      {evs.map((e) => (
        <div key={e.id} className="ev">
          <div className="row">
            {e.kind === 'URL' ? (
              <a href={e.url} target="_blank" rel="noreferrer noopener">{e.title}</a>
            ) : (
              <a href={`/api/evidence/${e.id}/file`}>{e.title}</a>
            )}
            <span className="tag">{e.kind === 'FILE' ? ext(e).slice(1).toUpperCase() : t('посилання')}</span>
            {e.validUntil && <span className={`tag ${isExpired(e) ? 'bad' : ''}`}>{isExpired(e) ? t('прострочено ') : t('чинний ')}{t('до')} {e.validUntil}</span>}
            {!checkable(e) && <span className="small muted" title={t('Текст цього доказу не читається автоматично — перевіряйте вручну')}>{t('без автоперевірки')}</span>}
          </div>
        </div>
      ))}

      <details style={{ marginTop: 6 }}>
        <summary className="small">{t('+ Додати файл або посилання до цього поля')}</summary>
        <div className="card" style={{ marginTop: 6 }}>
          <div className="row">
            <input placeholder={t('Назва (необов’язково)')} value={title} onChange={(e) => setTitle(e.target.value)} className="grow" />
            <label className="small muted">{t('чинний до')} <input type="date" value={validUntil} onChange={(e) => setValidUntil(e.target.value)} /></label>
          </div>
          <div className="row" style={{ marginTop: 6 }}>
            <input type="file" ref={fileRef} accept={EVIDENCE_ACCEPT} />
            <button className="primary" disabled={act.busy} onClick={() => void addFile()}>{t('Додати файл')}</button>
          </div>
          <div className="small muted">{EVIDENCE_HINT}</div>
          <div className="row" style={{ marginTop: 6 }}>
            <input placeholder="https://…" value={url} onChange={(e) => setUrl(e.target.value)} className="grow" />
            <button disabled={act.busy || !url} onClick={() => void addUrl()}>{t('Додати посилання')}</button>
          </div>
          {act.error && <Msg kind="err">{act.error}</Msg>}
        </div>
      </details>

      <h3>{t('Факти, що підтверджуються')}</h3>
      <div className="small muted">
        
        {t('Запишіть конкретні твердження з тексту (числа, дати, документи) і вкажіть, чим вони підтверджені. Помічник може звірити твердження з текстом документа.')}
      </div>
      {facts.length === 0 && <div className="small muted" style={{ marginTop: 4 }}>{t('Фактів ще немає.')}</div>}
      {facts.map((f) => (
        <FactCard key={f.id} fact={f} ev={(p.case.evidence ?? []).find((e) => e.id === f.evidence)} onView={onView} />
      ))}
      {evs.length > 0 &&
        (adding ? (
          <FactForm code={node.code} evs={evs} onView={onView} onClose={() => setAdding(false)} />
        ) : (
          <div style={{ marginTop: 6 }}>
            <button onClick={() => setAdding(true)}>{t('+ Додати факт')}</button>
          </div>
        ))}
    </>
  );
}

function FactForm({ code, evs, onView, onClose }: { code: string; evs: Evidence[]; onView: (v: ProjectView) => void; onClose: () => void }) {
  const [claim, setClaim] = useState('');
  const [evidence, setEvidence] = useState(evs[0]?.id ?? '');
  const [locator, setLocator] = useState('');
  const act = useAction();
  const save = () =>
    act.run(async () => {
      onView(await api.addFact({ code, evidence, claim, locator }));
      onClose();
    });
  return (
    <div className="card" style={{ marginTop: 6 }}>
      <textarea rows={2} maxLength={400} placeholder={t('Що стверджується, наприклад: «У 2024 р. опитано 12 роботодавців»')} value={claim} onChange={(e) => setClaim(e.target.value)} />
      <div className="row" style={{ marginTop: 6 }}>
        <select value={evidence} onChange={(e) => setEvidence(e.target.value)} style={{ maxWidth: 280 }}>
          {evs.map((e) => (
            <option key={e.id} value={e.id}>{e.title.slice(0, 60)}</option>
          ))}
        </select>
        <input placeholder={t('Де в документі (с. 5, п. 3.2)')} maxLength={120} value={locator} onChange={(e) => setLocator(e.target.value)} className="grow" />
      </div>
      <div className="row" style={{ marginTop: 6 }}>
        <button className="primary" disabled={act.busy || !claim.trim() || !evidence} onClick={() => void save()}>{t('Зберегти факт')}</button>
        <button onClick={onClose}>{t('Скасувати')}</button>
        <span className="small muted">{claim.length} / 400</span>
      </div>
      {act.error && <Msg kind="err">{act.error}</Msg>}
    </div>
  );
}

function FactCard({ fact, ev, onView }: { fact: Fact; ev?: Evidence; onView: (v: ProjectView) => void }) {
  const act = useAction();
  const ai = useFieldAi(`fact:${fact.id}`);
  const [edit, setEdit] = useState(false);
  const [claim, setClaim] = useState(fact.claim);
  const [locator, setLocator] = useState(fact.locator ?? '');
  const v = fact.verdict ? VERDICT[fact.verdict] : null;
  const canCheck = !!ev && checkable(ev);

  const saveEdit = () =>
    act.run(async () => {
      onView(await api.updateFact(fact.id, { claim, locator }));
      setEdit(false);
    });

  return (
    <div className={`fact ${fact.verified ? 'verified' : ''}`}>
      {edit ? (
        <>
          <textarea rows={2} maxLength={400} value={claim} onChange={(e) => setClaim(e.target.value)} />
          <div className="row" style={{ marginTop: 4 }}>
            <input value={locator} maxLength={120} onChange={(e) => setLocator(e.target.value)} placeholder={t('Де в документі')} className="grow" />
            <button className="primary" disabled={act.busy || !claim.trim()} onClick={() => void saveEdit()}>{t('Зберегти')}</button>
            <button onClick={() => setEdit(false)}>{t('Скасувати')}</button>
          </div>
          {claim.trim() !== fact.claim && fact.verdict && <div className="small muted">{t('Після зміни твердження результати перевірки буде скинуто.')}</div>}
        </>
      ) : (
        <>
          <div>{fact.claim}</div>
          <div className="small muted">
            {ev ? ev.title : t('доказ видалено')}
            {fact.locator ? ` · ${fact.locator}` : ''}
          </div>
        </>
      )}
      {v && !edit && (
        <div className="small" style={{ marginTop: 4 }}>
          <span className={`tag ${v.cls}`}>{v.icon} {v.label}</span>
          {fact.quote && <div className="quote">{q(fact.quote)}</div>}
          {fact.note && <div className="muted">{fact.note}</div>}
          <div className="muted">{t('Перевірено моделлю')} {fact.checkedBy}{t('; це підказка, остаточне рішення за вами.')}</div>
        </div>
      )}
      <div className="row small" style={{ marginTop: 6 }}>
        <button
          disabled={!!ai.busy || !canCheck}
          title={canCheck ? t('Модель знайде в тексті документа місце, що підтверджує твердження, і наведе цитату') : t('Автоматично читаються лише PDF із текстом, DOCX і TXT. Зображення, посилання та інші формати перевіряйте вручну.')}
          onClick={() => void aiActions.factcheck(fact.id)}
        >
          {ai.busy ? t('Перевіряю…') : v ? t('Перевірити ще раз') : t('Перевірити з документом')}
        </button>
        <label>
          <input type="checkbox" checked={!!fact.verified} onChange={(e) => void act.run(async () => onView(await api.updateFact(fact.id, { verified: e.target.checked })))} />  {t('перевірено мною')}
        </label>
        <div className="grow" />
        {!edit && <button onClick={() => setEdit(true)}>{t('Редагувати')}</button>}
        <button className="danger" onClick={() => window.confirm(t('Видалити факт?')) && void act.run(async () => onView(await api.deleteFact(fact.id)))}>{t('Видалити')}</button>
      </div>
      {(ai.error || act.error) && <Msg kind="err">{ai.error || act.error}</Msg>}
    </div>
  );
}
