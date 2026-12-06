import { useEffect, useState } from 'react';
import { api, fmtDate } from './api';
import type { AiStatus, MatrixView, ProjectView, Syllabus } from './types';
import { Msg, useAction } from './ui';
import { useMe } from './me';
import { t, q } from './i18n';

const SEV: Record<string, string> = { CRITICAL: t('критично'), MINOR: t('суттєво'), INFO: t('порада') };
const SRC: Record<string, string> = { RULE: t('правило'), AI: 'AI', DUP: t('схожість') };
const CRIT: Record<number, string> = { 2: t('Критерій 2 · структура й зміст'), 5: t('Критерій 5 · контроль і доброчесність'), 7: t('Критерій 7 · ресурси') };

export function SyllabusTab({ view, onView, ai }: { view: ProjectView; onView: (v: ProjectView) => void; ai: AiStatus | null }) {
  const me = useMe();
  const can = me.allow.includes('POST /api/syllabus/analyze');
  const [mx, setMx] = useState<MatrixView | null>(null);
  const [sel, setSel] = useState<Record<string, number[]>>({});
  const [note, setNote] = useState('');
  const act = useAction();
  const sy = view.project!.case.syllabi ?? [];
  const byKey = new Map(sy.map((s) => [s.key, s]));

  useEffect(() => { api.matrix().then(setMx).catch(() => undefined); }, []);
  const linked = (mx?.matrix.components ?? []).filter((c) => c.docId);
  const aiReady = !!ai?.status.running && !!ai?.model;
  const cloud = ai?.profile === 'cloud';

  const toggle = (key: string, i: number) =>
    setSel((s) => {
      const cur = s[key] ?? [];
      return { ...s, [key]: cur.includes(i) ? cur.filter((x) => x !== i) : [...cur, i] };
    });

  const render = (s: Syllabus) => {
    const fs = s.findings ?? [];
    const chosen = sel[s.key] ?? [];
    return (
      <div key={s.key} className="card">
        <div className="row">
          <b className="grow">{s.name}</b>
          {s.ects ? <span className="tag">{s.ects}  {t('кр.')}</span> : <span className="tag warn">{t('кредити не вказано')}</span>}
          <span className="tag">{t('ПРН:')} {(s.outcomes ?? []).join(', ') || '—'}</span>
          <span className="tag" title={t('Видано за останні 7 років')}>{t('літ.:')} {s.litRecent ?? 0}/{s.literature ?? 0}</span>
          {s.model && <span className="tag">AI: {s.model}</span>}
          <span className="small muted">{fmtDate(s.analyzedAt)}</span>
        </div>
        {s.summary && <div className="small" style={{ margin: '6px 0' }}>{s.summary}</div>}
        {fs.length === 0 && <div className="small muted" style={{ marginTop: 6 }}>{t('Знахідок немає.')}</div>}
        {[2, 5, 7].map((c) => {
          const items = fs.map((f, i) => ({ f, i })).filter((x) => x.f.criterion === c);
          if (items.length === 0) return null;
          return (
            <div key={c}>
              <h3>{CRIT[c]}</h3>
              {items.map(({ f, i }) => (
                <div key={i} className={`finding ${f.severity}`}>
                  <div className="row">
                    {!f.comment && can && <input type="checkbox" checked={chosen.includes(i)} onChange={() => toggle(s.key, i)} />}
                    <span className={`tag ${f.severity === 'CRITICAL' ? 'bad' : f.severity === 'MINOR' ? 'warn' : ''}`}>{SEV[f.severity]}</span>
                    <span className="tag">{SRC[f.source]}</span>
                    {f.source === 'AI' && !f.verified && <span className="tag warn" title={t('Цитату, яку навела модель, не знайдено в тексті')}>{t('без підтвердження цитатою')}</span>}
                    {f.comment && <span className="tag ok">{t('зауваження створено')}</span>}
                  </div>
                  <div style={{ marginTop: 4 }}>{f.text}</div>
                  {f.quote && <div className="small muted" style={{ marginTop: 2 }}>{q(f.quote)}</div>}
                </div>
              ))}
            </div>
          );
        })}
        <div className="row" style={{ marginTop: 8 }}>
          {can && (
            <>
              <button disabled={act.busy || chosen.length === 0} className="primary" onClick={() => void act.run(async () => {
                const r = await api.syllabusComments(s.key, chosen);
                onView(r.view);
                setSel({ ...sel, [s.key]: [] });
                setNote(t('Створено зауважень: {1}. Їх видно на вкладці «Аудит і зауваження».', r.created));
              })}>{t('Створити зауваження з вибраних (')}{chosen.length})</button>
              <button disabled={act.busy} onClick={() => void act.run(async () => { onView(await api.analyzeSyllabus({ key: s.key })); })}>{t('Повторити перевірку')}</button>
              <button disabled={act.busy || !aiReady} title={aiReady ? '' : t('Запустіть модель і виберіть її в «Налаштуваннях»')}
                onClick={() => void act.run(async () => { setNote(''); onView(await api.analyzeSyllabus({ key: s.key, ai: true })); })}>
                
                {t('AI-розбір')}{cloud ? ' ☁' : ''}
              </button>
            </>
          )}
          <div className="grow" />
          {can && <button className="danger" disabled={act.busy} onClick={() => void act.run(async () => onView(await api.deleteSyllabus(s.key)))}>{t('Видалити аналіз')}</button>}
        </div>
      </div>
    );
  };

  const orphan = sy.filter((s) => !linked.some((c) => c.code === s.key));

  return (
    <div className="page wide">
      <h2>{t('Аналіз РПНД (силабусів)')}</h2>
      <div className="small muted" style={{ marginBottom: 8 }}>
        
        {t('Перевіряє робочі програми дисциплін за критеріями 2, 5 і 7: кредити ЄКТС, програмні результати, шкалу оцінювання, академічну доброчесність, свіжість літератури та схожість між програмами. Правила працюють без моделі. AI-розбір додає змістовні зауваження, кожне з цитатою з тексту. Знахідки — це підказки: зауваженнями аудиту вони стають лише після вашого вибору. Файли РПНД беруться з «Джерел ОП» і прив’язуються до компонентів у «Матриці ПРН».')}
      </div>
      {cloud && <div className="banner">{t('Активний профіль — хмарний OpenAI: тексти РПНД для AI-розбору передаватимуться в хмару.')}</div>}
      {can && (
        <div className="row">
          <button className="primary" disabled={act.busy || linked.length === 0} onClick={() => void act.run(async () => { setNote(''); onView(await api.analyzeSyllabus({ all: true })); })}>
            
            {t('Перевірити всі РПНД за правилами (')}{linked.length})
          </button>
          {linked.length === 0 && <span className="small muted">{t('Спершу прив’яжіть файли РПНД до компонентів у «Матриці ПРН» (кнопка «Прочитати РПНД»).')}</span>}
        </div>
      )}
      {act.error && <Msg kind="err">{act.error}</Msg>}
      {act.busy && <div className="small muted" style={{ margin: '6px 0' }}>{t('Виконується… AI-розбір одного файлу може тривати кілька хвилин.')}</div>}
      {note && <Msg kind="ok">{note}</Msg>}

      <h3>{t('Компоненти з файлами РПНД')}</h3>
      {linked.length === 0 && <div className="muted">{t('Немає.')}</div>}
      {linked.map((c) => {
        const s = byKey.get(c.code);
        if (s) return render(s);
        return (
          <div key={c.code} className="card">
            <div className="row">
              <b className="grow">{c.code} {c.name}</b>
              <span className="small muted">{c.docName}</span>
              <span className="tag">{t('не перевірено')}</span>
              {can && <button disabled={act.busy} onClick={() => void act.run(async () => onView(await api.analyzeSyllabus({ key: c.code })))}>{t('Перевірити')}</button>}
            </div>
          </div>
        );
      })}
      {orphan.length > 0 && <h3>{t('Інші результати')}</h3>}
      {orphan.map(render)}
    </div>
  );
}
