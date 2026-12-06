import { useState } from 'react';
import { api, fmtDate } from './api';
import type { AnswerUpdate } from './types';
import type { HistoryVersion } from './api';
import { Msg, useAction } from './ui';
import { t } from './i18n';

type Seg = { op: string; text: string };

/** Історія версій тексту поля: перегляд, порівняння з поточним текстом, повернення до старої версії. */
export function HistoryPanel({ code, count, canRestore, textNow, onRestored }: {
  code: string; count: number; canRestore: boolean; textNow: string; onRestored: (u: AnswerUpdate) => void;
}) {
  const [open, setOpen] = useState(false);
  const [list, setList] = useState<HistoryVersion[]>([]);
  const [cmp, setCmp] = useState('');
  const [segs, setSegs] = useState<Seg[] | null>(null);
  const [stat, setStat] = useState<{ added: number; removed: number } | null>(null);
  const act = useAction();

  const load = () =>
    act.run(async () => {
      const r = await api.history(code);
      setList(r.versions);
      setCmp('');
      setSegs(null);
    });
  const toggle = () => {
    const next = !open;
    setOpen(next);
    if (next) void load();
  };
  const compare = (at: string) =>
    act.run(async () => {
      setCmp(at);
      const r = await api.diffVersions(code, at, 'current');
      setSegs(r.segments);
      setStat({ added: r.added, removed: r.removed });
    });

  if (count === 0 && !open) return null;
  return (
    <div style={{ marginTop: 10 }}>
      <button className="link" onClick={toggle}>{open ? t('Сховати історію версій') : t('Історія версій ({1})', count)}</button>
      {open && (
        <div>
          <div className="small muted">{t('Зберігаються останні 30 версій; правки одного автора підряд за 10 хвилин зливаються в одну.')}</div>
          {act.error && <Msg kind="err">{act.error}</Msg>}
          {list.length === 0 && !act.busy && <div className="small muted">{t('Збережених версій немає.')}</div>}
          {list.map((v, i) => (
            <div key={v.at} className="hist">
              <div className="row">
                <b>{fmtDate(v.at)}</b>
                <span className="small muted">{v.by || t('автор не вказаний')} · {v.chars}  {t('симв.')}</span>
                {i === 0 && v.current && <span className="tag ok">{t('поточна')}</span>}
                <div className="grow" />
                {!(i === 0 && v.current) && <button className="link" onClick={() => void compare(v.at)}>{t('порівняти з поточною')}</button>}
                {canRestore && !(i === 0 && v.current) && (
                  <button className="link" disabled={act.busy} onClick={() => confirm(t('Повернути цей текст? Поточний лишиться в історії.')) && void act.run(async () => {
                    onRestored(await api.restoreVersion(code, v.at));
                    await load();
                  })}>{t('повернути цю версію')}</button>
                )}
              </div>
              {cmp === v.at && segs && (
                <div style={{ marginTop: 6 }}>
                  <div className="small muted">{t('Зі старої версії → у поточну: додано слів')} {stat?.added}{t(', прибрано')} {stat?.removed}</div>
                  <div className="diffbox">
                    {segs.map((s, k) => <span key={k} className={s.op === '+' ? 'seg-add' : s.op === '-' ? 'seg-del' : ''}>{s.text}</span>)}
                  </div>
                </div>
              )}
              {cmp !== v.at && <div className="small" style={{ whiteSpace: 'pre-wrap', maxHeight: 80, overflow: 'hidden', color: '#555' }}>{v.text.slice(0, 300)}{v.text.length > 300 ? '…' : ''}</div>}
            </div>
          ))}
          {textNow === '' && list.length > 0 && <div className="small muted">{t('Поточний текст порожній.')}</div>}
        </div>
      )}
    </div>
  );
}
