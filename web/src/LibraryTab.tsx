import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, fmtDate } from './api';
import type { Framework, LibDoc, ProjectView } from './types';
import { Msg, useAction } from './ui';
import { useMe } from './me';
import { EVIDENCE_ACCEPT, EVIDENCE_HINT } from './Facts';
import { t } from './i18n';

const CATS = [t('Статут'), t('Положення'), t('Правила прийому'), t('Кадрове забезпечення'), t('Матеріально-технічна база'), t('Договори'), t('Інше')];

function expiry(d: LibDoc, today: string): 'bad' | 'warn' | '' {
  if (!d.validUntil) return '';
  if (d.validUntil < today) return 'bad';
  const lim = new Date(today);
  lim.setDate(lim.getDate() + 30);
  return d.validUntil <= lim.toISOString().slice(0, 10) ? 'warn' : '';
}

export function LibraryTab({ fw, view, onView }: { fw: Framework; view: ProjectView; onView: (v: ProjectView) => void }) {
  const me = useMe();
  const can = me.allow.includes('POST /api/library/file');
  const canAttach = me.allow.includes('POST /api/library/{id}/attach') && me.editable;
  const [docs, setDocs] = useState<LibDoc[]>([]);
  const [today, setToday] = useState('');
  const [cat, setCat] = useState('');
  const [title, setTitle] = useState('');
  const [category, setCategory] = useState('');
  const [approvedAt, setApprovedAt] = useState('');
  const [validUntil, setValidUntil] = useState('');
  const [url, setUrl] = useState('');
  const [edit, setEdit] = useState<LibDoc | null>(null);
  const [attach, setAttach] = useState<Record<string, string>>({});
  const [note, setNote] = useState('');
  const fileRef = useRef<HTMLInputElement>(null);
  const verRef = useRef<HTMLInputElement>(null);
  const [verFor, setVerFor] = useState('');
  const act = useAction();
  const p = view.project!;
  const fields = useMemo(() => fw.nodes.filter((n) => n.kind === 'FIELD' && (p.program.level === 'PhD' || !n.phdOnly)), [fw, p.program.level]);

  const load = useCallback(async () => {
    const r = await api.library();
    setDocs(r.docs);
    setToday(r.today);
  }, []);
  useEffect(() => { void act.run(load); }, [load]); // eslint-disable-line react-hooks/exhaustive-deps

  const cats = useMemo(() => Array.from(new Set([...CATS, ...docs.map((d) => d.category ?? '').filter(Boolean)])), [docs]);
  const shown = docs.filter((d) => !cat || (d.category ?? '') === cat);
  const usedIn = (id: string) => (p.case.evidence ?? []).filter((e) => e.libraryId === id);

  const addFile = () =>
    act.run(async () => {
      const f = fileRef.current?.files?.[0];
      if (!f) throw new Error(t('Оберіть файл'));
      const fd = new FormData();
      fd.append('file', f);
      fd.append('title', title);
      fd.append('category', category);
      fd.append('approvedAt', approvedAt);
      fd.append('validUntil', validUntil);
      await api.addLibraryFile(fd);
      if (fileRef.current) fileRef.current.value = '';
      setTitle('');
      await load();
    });
  const addUrl = () =>
    act.run(async () => {
      await api.addLibraryUrl({ title, url, category, validUntil });
      setUrl('');
      setTitle('');
      await load();
    });
  const newVersion = (id: string) =>
    act.run(async () => {
      const f = verRef.current?.files?.[0];
      if (!f) return;
      const fd = new FormData();
      fd.append('file', f);
      await api.libraryVersion(id, fd);
      if (verRef.current) verRef.current.value = '';
      setVerFor('');
      await load();
      onView(await api.project());
    });

  return (
    <div className="page wide">
      <h2>{t('Бібліотека документів закладу')}</h2>
      <div className="small muted" style={{ marginBottom: 8 }}>
        
        {t('Статут, положення, правила прийому та інші документи, що підтверджують багато полів. Додайте документ один раз і підключайте до полів — без повторних завантажень. Нова версія документа не затирає старі; підключені докази оновлюються однією кнопкою на вкладці «Докази». Бібліотека зберігається на цьому комп’ютері й не входить у файл .akop; у файл потрапляють лише ті документи, які підключено до справи.')}
      </div>
      {can && (
        <div className="card">
          <div className="row">
            <input placeholder={t('Назва документа')} value={title} onChange={(e) => setTitle(e.target.value)} className="grow" />
            <input list="libcats" placeholder={t('Категорія')} value={category} onChange={(e) => setCategory(e.target.value)} style={{ width: 200 }} />
            <datalist id="libcats">{cats.map((c) => <option key={c} value={c} />)}</datalist>
          </div>
          <div className="row" style={{ marginTop: 8 }}>
            <input type="file" ref={fileRef} accept={EVIDENCE_ACCEPT} />
            <label className="small muted">{t('затверджено')} <input type="date" value={approvedAt} onChange={(e) => setApprovedAt(e.target.value)} /></label>
            <label className="small muted">{t('чинний до')} <input type="date" value={validUntil} onChange={(e) => setValidUntil(e.target.value)} /></label>
            <button className="primary" disabled={act.busy} onClick={() => void addFile()}>{t('Додати файл')}</button>
          </div>
          <div className="small muted">{EVIDENCE_HINT}</div>
          <div className="row" style={{ marginTop: 8 }}>
            <input placeholder={t('https://… (сторінка сайту закладу)')} value={url} onChange={(e) => setUrl(e.target.value)} className="grow" />
            <button disabled={act.busy || !url} onClick={() => void addUrl()}>{t('Додати посилання')}</button>
          </div>
        </div>
      )}
      {act.error && <Msg kind="err">{act.error}</Msg>}
      {note && <Msg kind="ok">{note}</Msg>}

      <div className="row" style={{ margin: '8px 0' }}>
        <span className="small muted">{t('Категорія:')}</span>
        <select value={cat} onChange={(e) => setCat(e.target.value)}>
          <option value="">{t('усі (')}{docs.length})</option>
          {cats.map((c) => <option key={c} value={c}>{c} ({docs.filter((d) => (d.category ?? '') === c).length})</option>)}
        </select>
        <div className="grow" />
        {can && (
          <button disabled={act.busy} onClick={() => void act.run(async () => {
            const r = await api.checkLinks();
            setNote(r.checked === 0 ? t('Посилань для перевірки немає') : t('Перевірено посилань: {1}, не відкриваються: {2}', r.checked, r.broken));
            await load();
            onView(await api.project());
          })}>{t('Перевірити посилання')}</button>
        )}
      </div>
      {shown.length === 0 && <div className="muted">{t('Документів ще немає.')}</div>}
      {shown.map((d) => {
        const ex = expiry(d, today);
        const used = usedIn(d.id);
        return (
          <div key={d.id} className="card">
            <div className="row">
              <b className="grow">{d.title}</b>
              {d.category && <span className="tag">{d.category}</span>}
              <span className="tag">{d.kind === 'FILE' ? t('файл') : t('посилання')}</span>
              <span className="tag" title={t('Оновлено {1}', fmtDate(d.updatedAt))}>{t('версія')} {d.version}</span>
              {d.validUntil && <span className={`tag ${ex}`}>{ex === 'bad' ? t('не чинний з ') : t('чинний до ')}{d.validUntil}</span>}
              {d.kind === 'URL' && d.checkAt && (d.checkError || (d.checkCode ?? 0) >= 400
                ? <span className="tag bad" title={d.checkError}>{t('не відкривається')} {d.checkCode ? `(HTTP ${d.checkCode})` : ''}</span>
                : <span className="tag ok" title={t('Перевірено {1}', fmtDate(d.checkAt))}>{t('відкривається')}</span>)}
              {d.kind === 'FILE'
                ? <a href={`/api/library/${d.id}/file`}>{t('Завантажити')}</a>
                : <a href={d.url} target="_blank" rel="noreferrer noopener">{t('Відкрити')}</a>}
            </div>
            {d.approvedAt && <div className="small muted">{t('Затверджено')} {d.approvedAt}</div>}
            {d.note && <div className="small">{d.note}</div>}
            {(d.versions ?? []).length > 0 && d.kind === 'FILE' && (
              <div className="small muted">{t('Попередні версії:')}{' '}
                {(d.versions ?? []).map((v) => <a key={v.n} href={`/api/library/${d.id}/file?v=${v.n}`} style={{ marginRight: 8 }}>v{v.n} ({v.at.slice(0, 10)})</a>)}
              </div>
            )}
            <div className="small" style={{ marginTop: 4 }}>
              {used.length === 0 ? <span className="muted">{t('У справі поки не використано.')}</span> : <>{t('Використано у справі:')} {used.map((e) => (p.case.links ?? []).filter((l) => l.evidence === e.id).map((l) => l.answer).join(', ') || t('без прив’язки')).join('; ')}
                {used.some((e) => (e.libVersion ?? 0) < d.version) && <span className="tag warn" style={{ marginLeft: 6 }}>{t('у справі стара версія')}</span>}</>}
            </div>
            <div className="row" style={{ marginTop: 6 }}>
              {canAttach && (
                <>
                  <select value={attach[d.id] ?? ''} onChange={(e) => setAttach({ ...attach, [d.id]: e.target.value })} style={{ maxWidth: 300 }}>
                    <option value="">{t('підключити до поля…')}</option>
                    {fields.map((f) => <option key={f.code} value={f.code}>{f.code} {f.title.slice(0, 50)}</option>)}
                  </select>
                  <button disabled={act.busy || !attach[d.id]} onClick={() => void act.run(async () => {
                    onView(await api.attachLibrary(d.id, attach[d.id]));
                    setNote(t('Підключено до поля {1}', attach[d.id]));
                    setAttach({ ...attach, [d.id]: '' });
                  })}>{t('Підключити')}</button>
                </>
              )}
              <div className="grow" />
              {can && d.kind === 'FILE' && (
                verFor === d.id ? (
                  <>
                    <input type="file" ref={verRef} accept={EVIDENCE_ACCEPT} />
                    <button className="primary" disabled={act.busy} onClick={() => void newVersion(d.id)}>{t('Завантажити версію')}</button>
                    <button onClick={() => setVerFor('')}>{t('Скасувати')}</button>
                  </>
                ) : <button onClick={() => setVerFor(d.id)}>{t('Нова версія файлу…')}</button>
              )}
              {can && <button onClick={() => setEdit(edit?.id === d.id ? null : d)}>{t('Змінити дані')}</button>}
              {can && <button className="danger" disabled={act.busy} onClick={() => confirm(t('Прибрати документ із бібліотеки? Докази у справі, створені з нього, лишаться.')) && void act.run(async () => { const r = await api.deleteLibrary(d.id); setDocs(r.docs); })}>{t('Видалити')}</button>}
            </div>
            {edit?.id === d.id && (
              <div className="grid2" style={{ marginTop: 8 }}>
                <label className="fld2"><span className="small muted">{t('Назва')}</span><input value={edit.title} onChange={(e) => setEdit({ ...edit, title: e.target.value })} /></label>
                <label className="fld2"><span className="small muted">{t('Категорія')}</span><input list="libcats" value={edit.category ?? ''} onChange={(e) => setEdit({ ...edit, category: e.target.value })} /></label>
                <label className="fld2"><span className="small muted">{t('Затверджено')}</span><input type="date" value={edit.approvedAt ?? ''} onChange={(e) => setEdit({ ...edit, approvedAt: e.target.value })} /></label>
                <label className="fld2"><span className="small muted">{t('Чинний до')}</span><input type="date" value={edit.validUntil ?? ''} onChange={(e) => setEdit({ ...edit, validUntil: e.target.value })} /></label>
                {edit.kind === 'URL' && <label className="fld2" style={{ gridColumn: '1 / 3' }}><span className="small muted">{t('Адреса (зміна створює нову версію)')}</span><input value={edit.url ?? ''} onChange={(e) => setEdit({ ...edit, url: e.target.value })} /></label>}
                <label className="fld2" style={{ gridColumn: '1 / 3' }}><span className="small muted">{t('Примітка')}</span><input value={edit.note ?? ''} onChange={(e) => setEdit({ ...edit, note: e.target.value })} /></label>
                <div className="row"><button className="primary" disabled={act.busy} onClick={() => void act.run(async () => {
                  await api.updateLibrary(edit.id, { title: edit.title, category: edit.category ?? '', note: edit.note ?? '', approvedAt: edit.approvedAt ?? '', validUntil: edit.validUntil ?? '', url: edit.kind === 'URL' ? edit.url : '' });
                  setEdit(null);
                  await load();
                })}>{t('Зберегти')}</button><button onClick={() => setEdit(null)}>{t('Скасувати')}</button></div>
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
