import { useMemo, useRef, useState } from 'react';
import { api } from './api';
import type { ExpertRequest, Framework, ProjectView } from './types';
import { Msg, useAction } from './ui';
import { useMe } from './me';
import { EVIDENCE_ACCEPT } from './Facts';
import { t } from './i18n';

const ST: Record<string, string> = { OPEN: t('відкрито'), ANSWERED: t('відповідь надано'), CLOSED: t('закрито') };
const ST_CLS: Record<string, string> = { OPEN: 'bad', ANSWERED: 'warn', CLOSED: 'ok' };
const today = () => new Date().toISOString().slice(0, 10);

const blank = () => ({ date: today(), code: '', responsible: '', due: '', text: '', response: '', status: 'OPEN' });

/** Реєстр запитів експертної групи під час зовнішньої експертизи: хто відповідає, строк, відповідь і файли. */
export function RequestsPanel({ fw, view, onView }: { fw: Framework; view: ProjectView; onView: (v: ProjectView) => void }) {
  const me = useMe();
  const p = view.project!;
  const can = me.allow.includes('POST /api/requests');
  const active = p.case.state === 'EXTERNAL_REVIEW' || p.case.state === 'POST_ACCREDITATION';
  const list = (p.case.requests ?? []).filter((r) => !r.deleted).sort((a, b) => a.date.localeCompare(b.date));
  const [form, setForm] = useState(blank());
  const [edit, setEdit] = useState<string>('');
  const [show, setShow] = useState(false);
  const act = useAction();
  const fileRef = useRef<HTMLInputElement>(null);
  const [fileFor, setFileFor] = useState('');
  const sections = useMemo(() => fw.nodes.filter((n) => n.kind === 'SECTION' && (p.program.level === 'PhD' || !n.phdOnly)), [fw, p.program.level]);

  if (!active && list.length === 0) return null;
  const files = (id: string) => (p.case.evidence ?? []).filter((e) => e.request === id);
  const late = (r: ExpertRequest) => r.status === 'OPEN' && !!r.due && r.due < today();

  const startEdit = (r: ExpertRequest) => {
    setEdit(r.id);
    setShow(true);
    setForm({ date: r.date, code: r.code ?? '', responsible: r.responsible ?? '', due: r.due ?? '', text: r.text, response: r.response ?? '', status: r.status });
  };
  const reset = () => { setEdit(''); setForm(blank()); setShow(false); };
  const save = () =>
    act.run(async () => {
      onView(edit ? await api.updateRequest(edit, form) : await api.addRequest(form));
      reset();
    });
  const set = (k: keyof ReturnType<typeof blank>, v: string) => setForm((f) => ({ ...f, [k]: v }));

  return (
    <div className="card">
      <div className="row">
        <h2 style={{ margin: 0 }}>{t('Запити експертної групи')}</h2>
        <span className="small muted">{t('відкритих:')} {list.filter((r) => r.status === 'OPEN').length}</span>
        <div className="grow" />
        {can && active && !show && <button className="primary" onClick={() => setShow(true)}>{t('Зареєструвати запит')}</button>}
      </div>
      <div className="small muted">{t('Запити ЕГ під час експертизи: що просять, хто відповідає, до коли, що надіслано. Відповідь — текст і/або файли.')}</div>
      {act.error && <Msg kind="err">{act.error}</Msg>}
      {show && can && (
        <div style={{ marginTop: 8 }}>
          <div className="grid2">
            <label className="fld2"><span className="small muted">{t('Дата запиту')}</span><input type="date" value={form.date} onChange={(e) => set('date', e.target.value)} /></label>
            <label className="fld2"><span className="small muted">{t('Строк відповіді')}</span><input type="date" value={form.due} onChange={(e) => set('due', e.target.value)} /></label>
            <label className="fld2"><span className="small muted">{t('Критерій')}</span>
              <select value={form.code} onChange={(e) => set('code', e.target.value)}>
                <option value="">{t('— не вказано —')}</option>
                {sections.map((n) => <option key={n.code} value={n.code}>{n.code}. {n.title.slice(0, 60)}</option>)}
              </select>
            </label>
            <label className="fld2"><span className="small muted">{t('Відповідальний')}</span><input value={form.responsible} onChange={(e) => set('responsible', e.target.value)} placeholder={t('Прізвище та ініціали')} /></label>
          </div>
          <label className="fld2" style={{ marginTop: 8 }}><span className="small muted">{t('Запит')}</span><textarea rows={3} value={form.text} onChange={(e) => set('text', e.target.value)} placeholder={t('Що просить надати експертна група')} /></label>
          {edit && (
            <>
              <label className="fld2" style={{ marginTop: 8 }}><span className="small muted">{t('Відповідь')}</span><textarea rows={3} value={form.response} onChange={(e) => set('response', e.target.value)} /></label>
              <label className="fld2" style={{ marginTop: 8, maxWidth: 260 }}><span className="small muted">{t('Статус')}</span>
                <select value={form.status} onChange={(e) => set('status', e.target.value)}>
                  {Object.entries(ST).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                </select>
              </label>
            </>
          )}
          <div className="row" style={{ marginTop: 8 }}>
            <button className="primary" disabled={act.busy || !form.text.trim()} onClick={() => void save()}>{edit ? t('Зберегти') : t('Додати запит')}</button>
            <button onClick={reset}>{t('Скасувати')}</button>
          </div>
        </div>
      )}
      {list.map((r) => (
        <div key={r.id} className="hist" style={{ marginTop: 8 }}>
          <div className="row">
            <b>{r.date}</b>
            <span className={`tag ${ST_CLS[r.status]}`}>{ST[r.status]}</span>
            {r.code && <span className="tag">{t('критерій')} {r.code}</span>}
            {r.responsible && <span className="small muted">{t('відповідає:')} {r.responsible}</span>}
            {r.due && <span className={`tag ${late(r) ? 'bad' : ''}`}>{late(r) ? t('прострочено · ') : t('до ')}{r.due}</span>}
            <div className="grow" />
            {can && active && <button className="link" onClick={() => startEdit(r)}>{t('змінити / відповісти')}</button>}
            {can && active && <button className="link" disabled={act.busy} onClick={() => confirm(t('Видалити запит?')) && void act.run(async () => onView(await api.deleteRequest(r.id)))}>{t('видалити')}</button>}
          </div>
          <div style={{ whiteSpace: 'pre-wrap', marginTop: 4 }}>{r.text}</div>
          {r.response && <div className="small" style={{ whiteSpace: 'pre-wrap', marginTop: 4 }}><b>{t('Відповідь:')}</b> {r.response}</div>}
          <div className="row small" style={{ marginTop: 4 }}>
            {files(r.id).map((e) => (
              <span key={e.id} className="tag">
                <a href={`/api/evidence/${e.id}/file`}>{e.title}</a>
                {can && active && <> <button className="link" title={t('Видалити файл')} onClick={() => void act.run(async () => onView(await api.deleteEvidence(e.id)))}>×</button></>}
              </span>
            ))}
            {can && active && (fileFor === r.id ? (
              <>
                <input type="file" ref={fileRef} accept={EVIDENCE_ACCEPT} />
                <button className="primary" disabled={act.busy} onClick={() => void act.run(async () => {
                  const f = fileRef.current?.files?.[0];
                  if (!f) throw new Error(t('Оберіть файл'));
                  const fd = new FormData();
                  fd.append('file', f);
                  fd.append('purpose', 'EG_RESPONSE');
                  fd.append('request', r.id);
                  onView(await api.addEvidenceFile(fd));
                  setFileFor('');
                })}>{t('Додати файл відповіді')}</button>
                <button onClick={() => setFileFor('')}>{t('Скасувати')}</button>
              </>
            ) : <button className="link" onClick={() => setFileFor(r.id)}>{t('додати файл відповіді…')}</button>)}
          </div>
        </div>
      ))}
      {list.length > 0 && <div className="small muted" style={{ marginTop: 6 }}>{t('Реєстр також експортується у файл «Матриця» (вкладка «Перенесення»).')}</div>}
    </div>
  );
}
