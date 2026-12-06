import { useCallback, useEffect, useState } from 'react';
import { api, fmtDate } from './api';
import type { Comment, CommentKind, Severity3 } from './types';
import { Msg, useAction } from './ui';
import { ROLE, useCan, useMe } from './me';
import { t } from './i18n';

export const KIND_LABEL: Record<CommentKind, string> = {
  MISSING_EVIDENCE: t('Відсутній доказ'),
  OUTDATED: t('Застарілий документ'),
  INCOMPLETE: t('Неповне обґрунтування'),
  TECHNICAL: t('Технічна помилка'),
  COMMENT: t('Коментар'),
};
export const SEV_LABEL: Record<Severity3, string> = { INFO: t('Інформаційно'), MINOR: t('Несуттєве'), CRITICAL: t('Критичне') };
const SEV_CLS: Record<Severity3, string> = { INFO: '', MINOR: 'warn', CRITICAL: 'bad' };
const ST_LABEL = { OPEN: t('відкрите'), RESOLVED: t('вирішено'), WONT_FIX: t('не виправлятиметься') } as const;

/** Хто може додавати типізовані зауваження (решта лишає звичайні коментарі). */
export const canTyped = (role: string): boolean => [ROLE.auditor, ROLE.guarantor, ROLE.quality, ROLE.admin].includes(role as never);

/** Завантажує коментарі поля й оновлює їх після змін. */
export function useComments(code: string | null) {
  const [list, setList] = useState<Comment[]>([]);
  const [err, setErr] = useState('');
  const reload = useCallback(async () => {
    if (code === null) return;
    try {
      setList((await api.comments(code || undefined)).comments);
      setErr('');
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  }, [code]);
  useEffect(() => {
    void reload();
  }, [reload]);
  return { list, err, reload, setList };
}

export function CommentItem({ c, onChanged }: { c: Comment; onChanged: () => void }) {
  const me = useMe();
  const can = useCan();
  const [reply, setReply] = useState('');
  const [openForm, setOpenForm] = useState(false);
  const act = useAction();
  const author = c.role === me.role && c.author.toLowerCase() === me.name.toLowerCase();
  const closer = can('PUT /api/comments/{id}') && (author || [ROLE.guarantor, ROLE.quality, ROLE.admin].includes(me.role as never));
  const reopener = can('PUT /api/comments/{id}') && (author || [ROLE.auditor, ROLE.quality, ROLE.admin].includes(me.role as never));
  const set = (status: string) =>
    act.run(async () => {
      await api.setComment(c.id, status, reply);
      setReply('');
      setOpenForm(false);
      onChanged();
    });
  return (
    <div className={`cm ${c.status.toLowerCase()} ${c.kind === 'COMMENT' ? 'plain' : ''}`}>
      <div className="row small">
        {c.kind !== 'COMMENT' && <span className={`tag ${SEV_CLS[c.severity]}`}>{SEV_LABEL[c.severity]}</span>}
        <b>{KIND_LABEL[c.kind]}</b>
        <span className="muted">{c.author || t('без імені')} · {fmtDate(c.createdAt)}</span>
        {c.kind !== 'COMMENT' && <span className={`tag ${c.status === 'OPEN' ? 'warn' : 'ok'}`}>{ST_LABEL[c.status]}</span>}
      </div>
      <div className="cm-text">{c.text}</div>
      {c.resolution && <div className="cm-res small"><b>{t('Відповідь')}{c.closedBy ? ` (${c.closedBy})` : ''}:</b> {c.resolution}</div>}
      {c.kind !== 'COMMENT' && (
        <div className="row" style={{ marginTop: 4 }}>
          {c.status === 'OPEN' && closer && !openForm && <button className="linkbtn" onClick={() => setOpenForm(true)}>{t('Відповісти / закрити…')}</button>}
          {c.status !== 'OPEN' && reopener && <button className="linkbtn" disabled={act.busy} onClick={() => void set('OPEN')}>{t('Відкрити знову')}</button>}
        </div>
      )}
      {openForm && (
        <div style={{ marginTop: 4 }}>
          <textarea rows={2} placeholder={t('Відповідь (для «Не виправлятиму» — обґрунтування обов’язкове)')} value={reply} onChange={(e) => setReply(e.target.value)} />
          <div className="row" style={{ marginTop: 4 }}>
            <button className="primary" disabled={act.busy} onClick={() => void set('RESOLVED')}>{t('Вирішено')}</button>
            <button disabled={act.busy || !reply.trim()} onClick={() => void set('WONT_FIX')}>{t('Не виправлятиму')}</button>
            <button onClick={() => setOpenForm(false)}>{t('Скасувати')}</button>
          </div>
        </div>
      )}
      {act.error && <Msg kind="err">{act.error}</Msg>}
    </div>
  );
}

/** Коментарі та зауваження до одного поля + форма додавання. */
export function CommentsPanel({ code, onChanged }: { code: string; onChanged?: () => void }) {
  const me = useMe();
  const can = useCan();
  const { list, err, reload } = useComments(code);
  const [text, setText] = useState('');
  const [kind, setKind] = useState<CommentKind>('COMMENT');
  const [sev, setSev] = useState<Severity3>('MINOR');
  const act = useAction();
  const typed = canTyped(me.role);
  const changed = () => {
    void reload();
    onChanged?.();
  };
  const add = () =>
    act.run(async () => {
      await api.addComment({ code, kind: typed ? kind : 'COMMENT', severity: kind === 'COMMENT' ? 'INFO' : sev, text });
      setText('');
      changed();
    });
  const open = list.filter((c) => c.status === 'OPEN' && c.kind !== 'COMMENT').length;
  return (
    <div>
      <h3>
        
        {t('Зауваження й коментарі')} {open > 0 && <span className="tag bad">{t('відкритих:')} {open}</span>}
      </h3>
      {err && <Msg kind="err">{err}</Msg>}
      {list.length === 0 && <div className="small muted">{t('Поки що немає.')}</div>}
      {list.map((c) => <CommentItem key={c.id} c={c} onChanged={changed} />)}
      {can('POST /api/comments') && (
        <div style={{ marginTop: 8 }}>
          <textarea rows={2} placeholder={typed && kind !== 'COMMENT' ? t('Що не так і що виправити') : t('Коментар до поля')} value={text} onChange={(e) => setText(e.target.value)} />
          <div className="row" style={{ marginTop: 4 }}>
            {typed && (
              <>
                <select value={kind} onChange={(e) => setKind(e.target.value as CommentKind)}>
                  {(Object.keys(KIND_LABEL) as CommentKind[]).map((k) => <option key={k} value={k}>{KIND_LABEL[k]}</option>)}
                </select>
                {kind !== 'COMMENT' && (
                  <select value={sev} onChange={(e) => setSev(e.target.value as Severity3)}>
                    {(Object.keys(SEV_LABEL) as Severity3[]).map((k) => <option key={k} value={k}>{SEV_LABEL[k]}</option>)}
                  </select>
                )}
              </>
            )}
            <button className="primary" disabled={act.busy || !text.trim()} onClick={() => void add()}>
              {kind === 'COMMENT' || !typed ? t('Додати коментар') : t('Додати зауваження')}
            </button>
          </div>
          {act.error && <Msg kind="err">{act.error}</Msg>}
        </div>
      )}
    </div>
  );
}
