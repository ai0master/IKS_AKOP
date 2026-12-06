import { useRef, useState } from 'react';
import { api, fmtDate } from './api';
import type { ImportInfo, ProjectView, Resolution } from './types';
import { LEVELS, Msg, STATE_LABELS, useAction } from './ui';
import { t } from './i18n';

export function Welcome({ onView }: { onView: (v: ProjectView) => void }) {
  const [name, setName] = useState('');
  const [level, setLevel] = useState('B');
  const [edbo, setEdbo] = useState('');
  const act = useAction();
  return (
    <>
      <h1 style={{ marginBottom: 12 }}>{t('ІКС АКОП — помічник гаранта')}</h1>
      <div className="card">
        <h2>{t('Новий проєкт освітньої програми')}</h2>
        <div className="row">
          <input className="grow" placeholder={t('Назва ОП')} value={name} onChange={(e) => setName(e.target.value)} />
          <select value={level} onChange={(e) => setLevel(e.target.value)}>
            {Object.entries(LEVELS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
          </select>
          <input placeholder={t('ID в ЄДЕБО (необов’язково)')} value={edbo} onChange={(e) => setEdbo(e.target.value)} />
          <button className="primary" disabled={act.busy || !name.trim()} onClick={() => void act.run(async () => onView(await api.createProject(name.trim(), level, edbo.trim())))}>{t('Створити')}</button>
        </div>
        {act.error && <Msg kind="err">{act.error}</Msg>}
      </div>
      <div className="card">
        <h2>{t('Або відкрити файл проєкту (.akop) з іншого комп’ютера')}</h2>
        <ImportPanel onView={onView} />
      </div>
    </>
  );
}

export function ProjectTab({ view, onView }: { view: ProjectView; onView: (v: ProjectView) => void }) {
  const p = view.project!;
  return (
    <div className="page">
      <h2>{t('Проєкт')}</h2>
      <div className="card">
        <div><b>{p.program.name}</b> · {LEVELS[p.program.level] ?? p.program.level}{p.program.edboId ? t(' · ЄДЕБО {1}', p.program.edboId) : ''}</div>
        <div className="small muted">{t('Стан:')} {STATE_LABELS[p.case.state] ?? p.case.state}  {t('· ревізія')} {p.revision}  {t('· збережено')} {fmtDate(p.savedAt)} ({p.savedBy})</div>
      </div>

      <div className="card">
        <h3 style={{ marginTop: 0 }}>{t('Перенесення на інший комп’ютер')}</h3>
        <div className="small muted" style={{ marginBottom: 8 }}>
          
          {t('Експортуйте проєкт у файл .akop (текст відповідей у XML + файли доказів), перенесіть на флешці чи поштою, відкрийте на іншому ПК. Якщо там проєкт уже є, застосунок покаже, що змінилося з обох боків.')}
        </div>
        <a href="/api/export" download><button className="primary">{t('Зберегти файл проєкту (.akop)')}</button></a>
      </div>

      <div className="card">
        <h3 style={{ marginTop: 0 }}>{t('Відкрити файл проєкту')}</h3>
        <ImportPanel onView={onView} />
      </div>

      <div className="card">
        <h3 style={{ marginTop: 0 }}>{t('Журнал')}</h3>
        {[...(p.case.log ?? [])].reverse().slice(0, 40).map((l) => (
          <div key={l.id} className="small"><span className="muted">{fmtDate(l.at)}</span> {l.msg}</div>
        ))}
      </div>
    </div>
  );
}

function ImportPanel({ onView }: { onView: (v: ProjectView) => void }) {
  const ref = useRef<HTMLInputElement>(null);
  const [info, setInfo] = useState<ImportInfo | null>(null);
  const [res, setRes] = useState<Record<string, Resolution>>({});
  const act = useAction();

  const pick = () =>
    act.run(async () => {
      const f = ref.current?.files?.[0];
      if (!f) throw new Error(t('Оберіть файл .akop'));
      const i = await api.importFile(f);
      setInfo(i);
      const init: Record<string, Resolution> = {};
      i.plan?.conflicts?.forEach((c) => (init[c.code] = { choice: 'local', text: '' }));
      setRes(init);
    });

  const done = (v: ProjectView) => {
    setInfo(null);
    if (ref.current) ref.current.value = '';
    onView(v);
  };

  return (
    <div>
      <div className="row">
        <input type="file" ref={ref} accept=".akop,application/zip" />
        <button disabled={act.busy} onClick={() => void pick()}>{t('Перевірити файл')}</button>
      </div>
      {act.error && <Msg kind="err">{act.error}</Msg>}
      {info && (
        <div style={{ marginTop: 10 }}>
          <Msg kind="info">
            
            {t('Файл: «')}{info.programName}{t('», ревізія')} {info.revision}{t(', збережено')} {fmtDate(info.savedAt)} ({info.savedBy}).
          </Msg>
          {!info.hasLocal && (
            <button className="primary" disabled={act.busy} onClick={() => void act.run(async () => done(await api.importReplace(info.token)))}>{t('Відкрити як проєкт')}</button>
          )}
          {info.hasLocal && !info.sameProject && (
            <>
              <Msg kind="err">{t('Це інший проєкт, ніж відкритий зараз. Поточний проєкт буде замінено (резервну копію збережено в папці backups).')}</Msg>
              <button className="danger" disabled={act.busy} onClick={() => void act.run(async () => done(await api.importReplace(info.token)))}>{t('Замінити поточний проєкт')}</button>
            </>
          )}
          {info.hasLocal && info.sameProject && info.plan && (
            <>
              <div>
                
                {t('З файлу буде взято змін:')} <b>{info.plan.takeIncoming?.length ?? 0}</b>{t(', залишиться локальних:')} <b>{info.plan.keepLocal?.length ?? 0}</b>{t(', нових доказів:')} <b>{info.plan.newEvidence}</b>{t(', конфліктів:')} <b>{info.plan.conflicts?.length ?? 0}</b>.
              </div>
              {(info.plan.conflicts ?? []).map((c) => {
                const r = res[c.code] ?? { choice: 'local', text: '' };
                const set = (x: Partial<Resolution>) => setRes({ ...res, [c.code]: { ...r, ...x } });
                return (
                  <div key={c.code} className="card" style={{ marginTop: 8 }}>
                    <b>{c.code}. {c.title}</b>
                    <div className="diff" style={{ marginTop: 6 }}>
                      <div><div className="small muted">{t('Тут ·')} {fmtDate(c.localUpdated)}</div><pre>{c.localText}</pre></div>
                      <div><div className="small muted">{t('У файлі ·')} {fmtDate(c.incomingUpdated)}</div><pre>{c.incomingText}</pre></div>
                    </div>
                    <div className="row" style={{ marginTop: 6 }}>
                      {(['local', 'incoming', 'custom'] as const).map((k) => (
                        <label key={k} className="row"><input type="radio" checked={r.choice === k} onChange={() => set({ choice: k, text: k === 'custom' && !r.text ? c.localText : r.text })} /> {{ local: t('Залишити мій'), incoming: t('Взяти з файлу'), custom: t('Свій варіант') }[k]}</label>
                      ))}
                    </div>
                    {r.choice === 'custom' && <textarea rows={6} value={r.text} onChange={(e) => set({ text: e.target.value })} />}
                  </div>
                );
              })}
              <div className="row" style={{ marginTop: 10 }}>
                <button className="primary" disabled={act.busy || Object.values(res).some((r) => r.choice === 'custom' && !r.text.trim())} onClick={() => void act.run(async () => done(await api.importApply(info.token, res)))}>{t('Застосувати')}</button>
                <button onClick={() => setInfo(null)}>{t('Скасувати')}</button>
              </div>
              <div className="small muted" style={{ marginTop: 6 }}>{t('Перед застосуванням автоматично створюється резервна копія проєкту.')}</div>
            </>
          )}
        </div>
      )}
    </div>
  );
}
