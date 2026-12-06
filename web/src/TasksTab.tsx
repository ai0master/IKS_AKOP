import { useMemo, useState } from 'react';
import { api } from './api';
import type { AnswerUpdate, Framework, ProjectView } from './types';
import type { Tab } from './nav';
import { Msg, useAction } from './ui';
import { ROLE, useCan, useMe } from './me';
import { t } from './i18n';

interface Props {
  fw: Framework;
  view: ProjectView;
  onUpdate: (u: AnswerUpdate) => void;
  onGo: (t: Tab, field?: string) => void;
}

type Filter = 'all' | 'mine' | 'free' | 'open';

/** «Мої задачі»: виконавцю — призначені поля; гаранту й координатору — ще й призначення виконавців. */
export function TasksTab({ fw, view, onUpdate, onGo }: Props) {
  const me = useMe();
  const can = useCan();
  const act = useAction();
  const isExec = me.role === ROLE.executor;
  const canAssign = can('PUT /api/answers/{code}/assignee') && me.editable;
  const [filter, setFilter] = useState<Filter>(isExec ? 'mine' : 'all');
  const [bulk, setBulk] = useState('');
  const [sec, setSec] = useState('');

  const level = view.project!.program.level;
  const fields = useMemo(() => fw.nodes.filter((n) => n.kind === 'FIELD' && (level === 'PhD' || !n.phdOnly)), [fw, level]);
  const sections = fw.nodes.filter((n) => n.kind === 'SECTION' && (level === 'PhD' || !n.phdOnly));
  const secOf = (code: string) => code.split('.')[0];
  const names = useMemo(() => {
    const s = new Set<string>();
    Object.values(view.answers ?? {}).forEach((a) => a.assignee && s.add(a.assignee));
    if (me.name) s.add(me.name);
    return [...s].sort();
  }, [view.answers, me.name]);

  const rows = fields.filter((f) => {
    const a = view.answers?.[f.code];
    if (!a) return false;
    if (sec && secOf(f.code) !== sec) return false;
    const mine = !!a.assignee && !!me.name && a.assignee.toLowerCase() === me.name.toLowerCase();
    if (isExec) return mine;
    return filter === 'all' || (filter === 'mine' && mine) || (filter === 'free' && !a.assignee) || (filter === 'open' && (a.open ?? 0) > 0);
  });

  const assign = (code: string, name: string) =>
    act.run(async () => {
      onUpdate(await api.assign(code, name));
    });
  const assignAll = () =>
    act.run(async () => {
      for (const f of rows) {
        if ((view.answers?.[f.code]?.assignee ?? '') !== bulk.trim()) onUpdate(await api.assign(f.code, bulk.trim()));
      }
    });

  return (
    <div className="page wide">
      <h2>{isExec ? t('Мої задачі') : t('Призначення виконавців')}</h2>
      <div className="small muted" style={{ marginBottom: 8 }}>
        {isExec
          ? t('Поля, призначені вам. Пишіть текст, додавайте докази й передавайте гаранту на перевірку. Інші поля вам недоступні.')
          : t('Призначте відповідального за кожне поле. Виконавець бачить і змінює лише свої поля; поле без виконавця веде гарант.')}
        {!me.editable && t(' У поточному стані справи призначення не змінюються.')}
      </div>
      {act.error && <Msg kind="err">{act.error}</Msg>}
      <div className="card row">
        {!isExec && (
          <>
            <select value={filter} onChange={(e) => setFilter(e.target.value as Filter)}>
              <option value="all">{t('Усі поля')}</option>
              <option value="free">{t('Без виконавця')}</option>
              <option value="mine">{t('Призначені мені')}</option>
              <option value="open">{t('Із зауваженнями')}</option>
            </select>
            <select value={sec} onChange={(e) => setSec(e.target.value)}>
              <option value="">{t('Усі розділи')}</option>
              {sections.map((s) => <option key={s.code} value={s.code}>{s.code}. {s.title.slice(0, 50)}</option>)}
            </select>
          </>
        )}
        <span className="muted small grow">{t('Показано полів:')} {rows.length}</span>
        {canAssign && !isExec && (
          <>
            <input list="people" placeholder={t('Виконавець для всіх показаних')} value={bulk} onChange={(e) => setBulk(e.target.value)} />
            <button disabled={act.busy || rows.length === 0} onClick={() => void assignAll()}>{bulk.trim() ? t('Призначити всім показаним') : t('Зняти призначення з усіх показаних')}</button>
          </>
        )}
        <datalist id="people">{names.map((n) => <option key={n} value={n} />)}</datalist>
      </div>
      {rows.length === 0 && <div className="card muted">{isExec ? t('Вам ще нічого не призначено. Попросіть гаранта призначити поля на ваше ім’я.') : t('Немає полів за цим фільтром.')}</div>}
      <div className="card">
        {rows.map((f) => {
          const a = view.answers![f.code];
          return (
            <div key={f.code} className="rd-row">
              <span className="small muted" style={{ width: 38 }}>{f.code}</span>
              <span className="grow">{f.title}</span>
              {a.verified ? <span className="tag ok">{t('верифіковано')}</span> : a.state === 'NEEDS_CORRECTION' ? <span className="tag bad">{t('є зауваження')}</span> : a.status.ready || a.submittedAt ? <span className="tag">{t('передано')}</span> : a.status.empty ? <span className="tag">{t('порожнє')}</span> : <span className="tag warn">{t('чернетка')}</span>}
              {(a.open ?? 0) > 0 && <span className="tag bad">{t('зауважень:')} {a.open}</span>}
              {canAssign && !isExec ? (
                <input list="people" style={{ width: 180 }} defaultValue={a.assignee ?? ''} key={`${f.code}-${a.assignee ?? ''}`} placeholder={t('виконавець')}
                  onBlur={(e) => e.target.value.trim() !== (a.assignee ?? '') && void assign(f.code, e.target.value)} onKeyDown={(e) => e.key === 'Enter' && (e.target as HTMLInputElement).blur()} />
              ) : (
                !isExec && <span className="small muted" style={{ width: 180 }}>{a.assignee || '—'}</span>
              )}
              <button onClick={() => onGo('fill', f.code)}>{t('Відкрити')}</button>
            </div>
          );
        })}
      </div>
    </div>
  );
}
