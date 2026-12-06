import { useEffect, useMemo, useRef, useState } from 'react';
import { api, fmtDate } from './api';
import type { Framework, LibDoc, ProjectView } from './types';
import { Msg, useAction } from './ui';
import { EVIDENCE_ACCEPT, EVIDENCE_HINT, isExpired } from './Facts';
import { useMe } from './me';
import { t } from './i18n';

export function Evidence({ fw, view, onView }: { fw: Framework; view: ProjectView; onView: (v: ProjectView) => void }) {
  const me = useMe();
  const p = view.project!;
  const level = p.program.level;
  const fields = useMemo(() => fw.nodes.filter((n) => n.kind === 'FIELD' && (level === 'PhD' || !n.phdOnly)), [fw, level]);
  const evs = (p.case.evidence ?? []).filter((e) => !e.purpose);
  const [lib, setLib] = useState<Record<string, LibDoc>>({});
  const [note, setNote] = useState('');
  const verRef = useRef<HTMLInputElement>(null);
  const [verFor, setVerFor] = useState('');
  useEffect(() => {
    api.library().then((r) => setLib(Object.fromEntries(r.docs.map((d) => [d.id, d])))).catch(() => undefined);
  }, [p.revision]);
  const links = p.case.links ?? [];
  const act = useAction();
  const fileRef = useRef<HTMLInputElement>(null);
  const [title, setTitle] = useState('');
  const [url, setUrl] = useState('');
  const [code, setCode] = useState('');
  const [validUntil, setValidUntil] = useState('');

  const addFile = () =>
    act.run(async () => {
      const f = fileRef.current?.files?.[0];
      if (!f) throw new Error(t('Оберіть файл'));
      const fd = new FormData();
      fd.append('file', f);
      fd.append('title', title);
      fd.append('code', code);
      fd.append('validUntil', validUntil);
      onView(await api.addEvidenceFile(fd));
      if (fileRef.current) fileRef.current.value = '';
      setTitle('');
    });

  const addUrl = () =>
    act.run(async () => {
      onView(await api.addEvidenceUrl({ title, url, code }));
      setUrl('');
      setTitle('');
    });

  return (
    <div className="page">
      <h2>{t('Докази')}</h2>
      <div className="card">
        <div className="row">
          <input placeholder={t('Назва (необов’язково)')} value={title} onChange={(e) => setTitle(e.target.value)} className="grow" />
          <select value={code} onChange={(e) => setCode(e.target.value)} style={{ maxWidth: 320 }}>
            <option value="">{t('Без прив’язки до поля')}</option>
            {fields.map((f) => (
              <option key={f.code} value={f.code}>{f.code} {f.title.slice(0, 60)}</option>
            ))}
          </select>
        </div>
        <div className="row" style={{ marginTop: 8 }}>
          <input type="file" ref={fileRef} accept={EVIDENCE_ACCEPT} />
          <label className="small muted">{t('чинний до')} <input type="date" value={validUntil} onChange={(e) => setValidUntil(e.target.value)} /></label>
          <button className="primary" disabled={act.busy} onClick={() => void addFile()}>{t('Додати файл')}</button>
        </div>
        <div className="small muted">{EVIDENCE_HINT}</div>
        <div className="row" style={{ marginTop: 8 }}>
          <input placeholder="https://…" value={url} onChange={(e) => setUrl(e.target.value)} className="grow" />
          <button disabled={act.busy || !url} onClick={() => void addUrl()}>{t('Додати посилання')}</button>
        </div>
        {act.error && <Msg kind="err">{act.error}</Msg>}
        <div className="row" style={{ marginTop: 8 }}>
          <span className="small muted">{t('Документи закладу (статут, положення) підключайте з вкладки «Бібліотека документів».')}</span>
          <div className="grow" />
          <button disabled={act.busy} onClick={() => void act.run(async () => {
            const r = await api.checkLinks();
            setNote(r.checked === 0 ? t('Посилань для перевірки немає') : t('Перевірено посилань: {1}, не відкриваються: {2}', r.checked, r.broken));
            onView(await api.project());
          })}>{t('Перевірити всі посилання')}</button>
        </div>
        {note && <div className="small">{note}</div>}
      </div>

      {evs.length === 0 && <div className="muted">{t('Доказів ще немає.')}</div>}
      {evs.map((e) => {
        const linked = links.filter((l) => l.evidence === e.id).map((l) => l.answer);
        const facts = (p.case.facts ?? []).filter((f) => f.evidence === e.id);
        return (
          <div key={e.id} className="card">
            <div className="row">
              <b className="grow">{e.title}</b>
              <span className="tag">{e.kind === 'FILE' ? t('файл') : t('посилання')}</span>
              {e.validUntil && <span className={`tag ${isExpired(e) ? 'bad' : ''}`}>{isExpired(e) ? t('прострочено ') : ''}{t('до')} {e.validUntil}</span>}
              {e.libraryId && <span className="tag" title={t('Документ підключено з бібліотеки закладу')}>{t('з бібліотеки')}</span>}
              {e.kind === 'FILE' && (e.version ?? 1) > 1 && <span className="tag">{t('версія')} {e.version}</span>}
              {e.libraryId && lib[e.libraryId] && (e.libVersion ?? 0) < lib[e.libraryId].version && (
                <button className="primary" disabled={act.busy} title={t('У бібліотеці версія {1}, у справі — {2}', lib[e.libraryId].version, e.libVersion ?? 1)}
                  onClick={() => void act.run(async () => onView(await api.syncEvidence(e.id)))}>{t('Оновити до версії')} {lib[e.libraryId].version}</button>
              )}
              {e.libraryId && !lib[e.libraryId] && <span className="tag warn" title={t('Документ видалено з бібліотеки; у справі лишилась копія')}>{t('немає в бібліотеці')}</span>}
              {e.kind === 'URL' && e.checkAt && ((e.checkError || (e.checkCode ?? 0) >= 400)
                ? <span className="tag bad" title={`${e.checkError ?? ''} ${fmtDate(e.checkAt)}`}>{t('не відкривається')}{e.checkCode ? ` (HTTP ${e.checkCode})` : ''}</span>
                : <span className="tag ok" title={t('Перевірено {1}', fmtDate(e.checkAt))}>{t('відкривається')}</span>)}
              {e.kind === 'FILE' ? <a href={`/api/evidence/${e.id}/file`}>{t('Завантажити')}</a> : <a href={e.url} target="_blank" rel="noreferrer noopener">{t('Відкрити')}</a>}
              <button className="danger" disabled={act.busy} onClick={() => confirm(t('Видалити доказ і його прив’язки?')) && void act.run(async () => onView(await api.deleteEvidence(e.id)))}>{t('Видалити')}</button>
            </div>
            {e.kind === 'FILE' && (
              <div className="row small" style={{ marginTop: 4 }}>
                {(e.versions ?? []).length > 0 && (
                  <span className="muted">{t('Попередні версії:')}{' '}
                    {(e.versions ?? []).map((v) => <a key={v.n} href={`/api/evidence/${e.id}/file?v=${v.n}`} style={{ marginRight: 8 }} title={`${fmtDate(v.at)} ${v.by ?? ''}`}>v{v.n}</a>)}
                  </span>
                )}
                {!e.libraryId && me.editable && (
                  verFor === e.id ? (
                    <>
                      <input type="file" ref={verRef} accept={EVIDENCE_ACCEPT} />
                      <button className="primary" disabled={act.busy} onClick={() => void act.run(async () => {
                        const f = verRef.current?.files?.[0];
                        if (!f) throw new Error(t('Оберіть файл'));
                        const fd = new FormData();
                        fd.append('file', f);
                        onView(await api.evidenceVersion(e.id, fd));
                        setVerFor('');
                      })}>{t('Завантажити нову версію')}</button>
                      <button onClick={() => setVerFor('')}>{t('Скасувати')}</button>
                    </>
                  ) : <button className="link" onClick={() => setVerFor(e.id)}>{t('Нова версія файлу…')}</button>
                )}
              </div>
            )}
            {facts.length > 0 && (
              <ul className="small" style={{ margin: '6px 0 0' }}>
                {facts.map((f) => (
                  <li key={f.id}>
                    <span className="muted">{f.answer}:</span> {f.claim}
                    {f.locator ? <span className="muted"> ({f.locator})</span> : null}
                    {f.verdict === 'SUPPORTS' || f.verified ? ' ✓' : ''}
                  </li>
                ))}
              </ul>
            )}
            <div className="row small" style={{ marginTop: 6 }}>
              <span className="muted">{t('Прив’язано до:')}</span>
              {linked.length === 0 && <span className="muted">—</span>}
              {linked.map((c) => (
                <span key={c} className="tag">
                  {c} <button className="link" title={t('Відв’язати')} onClick={() => void act.run(async () => onView(await api.linkEvidence(e.id, c, false)))}>×</button>
                </span>
              ))}
              <select value="" onChange={(ev) => ev.target.value && void act.run(async () => onView(await api.linkEvidence(e.id, ev.target.value, true)))}>
                <option value="">{t('+ прив’язати до поля…')}</option>
                {fields.filter((f) => !linked.includes(f.code)).map((f) => (
                  <option key={f.code} value={f.code}>{f.code} {f.title.slice(0, 50)}</option>
                ))}
              </select>
            </div>
          </div>
        );
      })}
    </div>
  );
}
