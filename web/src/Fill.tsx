import { useEffect, useMemo, useRef, useState } from 'react';
import { api, fmtDate } from './api';
import { HistoryPanel } from './History';
import type { AnswerUpdate, DraftResult, Framework, FNode, ProjectView, Review, SecondOpinion } from './types';
import { Counter, Msg, ViaTag, errText, useAction } from './ui';
import { EvidenceBlock } from './Facts';
import { aiActions, registerInserter, useBusyCodes, useFieldAi } from './aiStore';
import { clearField, peekField } from './nav';
import { CommentsPanel } from './Comments';
import { ROLE, useCan, useMe } from './me';
import { GuidePanel } from './GuidePanel';
import { ChatPanel } from './ChatPanel';
import { t } from './i18n';

const FIELD_STATE: Record<string, string> = {
  NOT_STARTED: t('не розпочато'), IN_PROGRESS: t('у роботі'), SUBMITTED_TO_GUARANTOR: t('подано гаранту'), IN_AUDIT: t('на аудиті'),
  NEEDS_CORRECTION: t('потребує виправлення'), VERIFIED: t('верифіковано'),
};

interface Props {
  fw: Framework;
  nodes: Map<string, FNode>;
  view: ProjectView;
  onUpdate: (u: AnswerUpdate) => void;
  onView?: (v: ProjectView) => void;
}

export function Fill({ fw, nodes, view, onUpdate, onView }: Props) {
  const level = view.project!.program.level;
  const visible = useMemo(() => fw.nodes.filter((n) => level === 'PhD' || !n.phdOnly), [fw, level]);
  const sections = visible.filter((n) => n.kind === 'SECTION');
  const sectionOf = (code: string): string => {
    let n = nodes.get(code);
    while (n && n.parent) n = nodes.get(n.parent);
    return n?.code ?? '';
  };
  const [sel, setSel] = useState<string>(() => {
    const want = peekField();
    if (want && nodes.get(want)?.kind === 'FIELD') return want;
    return visible.find((n) => n.kind === 'FIELD')?.code ?? '';
  });
  useEffect(() => clearField(), []);
  const [open, setOpen] = useState<string>(() => sectionOf(sel));

  const busy = new Set(useBusyCodes());
  const stats = new Map((view.sections ?? []).map((s) => [s.section, s]));
  const node = nodes.get(sel);

  return (
    <div className="layout">
      <div className="side">
        {sections.map((s) => {
          const st = stats.get(s.code);
          const pct = st && st.total ? Math.round((st.ready / st.total) * 100) : 0;
          return (
            <div key={s.code}>
              <div className={`sec ${open === s.code ? 'on' : ''}`} onClick={() => setOpen(open === s.code ? '' : s.code)}>
                <span>
                  {s.code}. {s.title}
                </span>
                <span className="small muted">{st ? `${st.ready}/${st.total}` : ''}</span>
              </div>
              <div className="bar"><i style={{ width: `${pct}%` }} /></div>
              {open === s.code &&
                visible
                  .filter((n) => n.kind !== 'SECTION' && sectionOf(n.code) === s.code)
                  .map((n) =>
                    n.kind === 'GROUP' ? (
                      <div key={n.code} className="small muted" style={{ padding: '6px 8px 2px 14px' }}>
                        {n.code} {n.title}
                      </div>
                    ) : (
                      <div key={n.code} className={`fld ${sel === n.code ? 'on' : ''}`} onClick={() => setSel(n.code)} title={n.title}>
                        <span className={`dot ${dotClass(view, n.code)}`} />
                        <span className="grow">
                          {n.code} {n.title}
                        </span>
                        {view.answers?.[n.code]?.hidden && <span className="small muted" title={t('Поле недоступне для вашої ролі')}>🔒</span>}
                        {(view.answers?.[n.code]?.open ?? 0) > 0 && <span className="tag bad" title={t('Відкриті зауваження')}>{view.answers?.[n.code]?.open}</span>}
                        {view.answers?.[n.code]?.verified && <span className="small" title={t('Верифіковано аудитором')} style={{ color: 'var(--ok)' }}>✓</span>}
                        {busy.has(n.code) && <span className="small" title={t('Модель працює над цим полем')}>⏳</span>}
                      </div>
                    ),
                  )}
            </div>
          );
        })}
      </div>
      <div className="main">
        {node && node.kind === 'FIELD' ? (
          <Editor key={node.code} node={node} nodes={nodes} view={view} onUpdate={onUpdate} onView={onView ?? (() => undefined)} />
        ) : (
          <div className="muted">{t('Оберіть поле зліва.')}</div>
        )}
      </div>
    </div>
  );
}

function dotClass(view: ProjectView, code: string): string {
  const st = view.answers?.[code]?.status;
  if (!st) return '';
  if (st.over) return 'over';
  if (st.ready) return 'ready';
  if (!st.empty) return 'fill';
  return '';
}

function Editor({ node, nodes, view, onUpdate, onView }: { node: FNode; onView: (v: ProjectView) => void } & Pick<Props, 'nodes' | 'view' | 'onUpdate'>) {
  const ans = view.answers?.[node.code];
  const me = useMe();
  const can = useCan();
  const canEdit = !!ans?.canEdit;
  const saved = ans?.text ?? '';
  const [text, setText] = useState(saved);
  const [saveErr, setSaveErr] = useState('');
  const [state, setState] = useState<'saved' | 'dirty' | 'saving'>('saved');
  const dirty = useRef(false);
  const latest = useRef(saved);
  const timer = useRef<number>();
  const ai = useFieldAi(node.code);
  const act = useAction();
  const { review, outline, draft, opinion } = ai;
  const [srcCount, setSrcCount] = useState<number | null>(null);
  const evCount = (view.project?.case.links ?? []).filter((l) => l.answer === node.code).length; // докази, прикріплені до цього поля
  const [unchecked, setUncheckedState] = useState(() => isUnchecked(node.code));
  const setUnchecked = (on: boolean) => {
    markUnchecked(node.code, on);
    setUncheckedState(on);
  };

  const canSources = can('GET /api/sources');
  useEffect(() => {
    if (!canSources) return;
    api.sources().then((l) => setSrcCount(l.docs.length)).catch(() => setSrcCount(0));
  }, [canSources]);

  // поки це поле відкрите, фонова чернетка може вставитися в нього сама (якщо воно порожнє)
  useEffect(
    () =>
      registerInserter(node.code, {
        isEmpty: () => latest.current.trim() === '',
        insert: (t) => {
          change(t);
          setUnchecked(true);
        },
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [node.code],
  );
  const applyText = (value: string, mode: 'replace' | 'append') => {
    change(mode === 'replace' || latest.current.trim() === '' ? value : latest.current.replace(/\s+$/, '') + '\n\n' + value);
    setUnchecked(true);
  };
  const applyDraft = (mode: 'replace' | 'append') => {
    if (!draft) return;
    applyText(draft.text, mode);
    aiActions.clearDraftText(node.code);
  };

  const save = async (value: string) => {
    setState('saving');
    try {
      const u = await api.putAnswer(node.code, value);
      if (latest.current === value) {
        dirty.current = false;
        setState('saved');
      }
      setSaveErr('');
      onUpdate(u);
    } catch (e) {
      setSaveErr(errText(e));
      setState('dirty');
    }
  };

  const change = (v: string) => {
    setText(v);
    if (v.trim() === '') setUnchecked(false);
    latest.current = v;
    dirty.current = true;
    setState('dirty');
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => void save(v), 800);
  };

  // при переході на інше поле чи вкладку — зберегти незбережене
  useEffect(
    () => () => {
      window.clearTimeout(timer.current);
      if (dirty.current) void api.putAnswer(node.code, latest.current).then(onUpdate).catch(() => undefined);
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );

  const st = ans?.status;
  const length = [...text].length;
  const limit = st?.limit ?? node.maxChars;
  const path: string[] = [];
  for (let p = nodes.get(node.parent); p; p = p.parent ? nodes.get(p.parent) : undefined) path.unshift(`${p.code} ${p.title}`);
  const numeric = node.fieldType === 'NUMERIC';
  const isUrl = node.fieldType === 'URL';

  const reload = async () => onView(await api.project());
  const canAssign = can('PUT /api/answers/{code}/assignee') && me.editable;
  const isExec = me.role === ROLE.executor;
  const people = [...new Set(Object.values(view.answers ?? {}).map((a) => a.assignee).filter(Boolean) as string[])];
  const [assignee, setAssignee] = useState(ans?.assignee ?? '');
  useEffect(() => setAssignee(ans?.assignee ?? ''), [ans?.assignee]);
  const saveAssignee = () =>
    assignee.trim() !== (ans?.assignee ?? '') &&
    act.run(async () => {
      onUpdate(await api.assign(node.code, assignee));
    });
  const why = !me.editable
    ? t('У цьому стані справи тексти й докази не змінюються (БП-06).')
    : isExec
      ? me.state === 'REVISION_REQUIRED'
        ? t('У полі немає відкритих зауважень, тож воно не повернуто вам на доопрацювання.')
        : t('Це поле призначене не вам.')
      : t('Ваша роль лише переглядає текст цього поля.');

  const submit = (on: boolean) =>
    act.run(async () => {
      if (dirty.current) await save(latest.current);
      onUpdate(await api.submitAnswer(node.code, on));
    });
  const setReady = (ready: boolean) =>
    act.run(async () => {
      if (dirty.current) await save(latest.current);
      onUpdate(await api.setReady(node.code, ready));
    });

  if (ans?.hidden) {
    return (
      <div className="card">
        <div className="small muted">{path.join(' › ')}</div>
        <h2>{node.code}. {node.title}</h2>
        <Msg kind="info">
          {me.role === ROLE.expert ? t('Експерт бачить лише верифіковані поля — це поле ще не верифіковано аудитором.') : t('Це поле призначене іншому виконавцю й недоступне вам.')}
        </Msg>
      </div>
    );
  }

  return (
    <div className="card">
      <div className="small muted">{path.join(' › ')}</div>
      <h2>
        {node.code}. {node.title}
      </h2>
      <div className="row small muted" style={{ marginBottom: 8 }}>
        <span className="tag">{{ SHORT: t('Коротке'), LONG: t('Довге'), NUMERIC: t('Число'), URL: t('Посилання') }[node.fieldType] ?? node.fieldType}</span>
        {node.note && <span>{node.note}</span>}
        {node.phdOnly && <span className="tag warn">{t('лише PhD')}</span>}
        {ans?.state && <span className={`tag ${ans.state === 'VERIFIED' ? 'ok' : ans.state === 'NEEDS_CORRECTION' ? 'bad' : ans.state === 'NOT_STARTED' ? '' : 'warn'}`} title={t('Стан пункту самооцінювання')}>{FIELD_STATE[ans.state]}</span>}
        {ans?.submittedAt && <span className="tag" title={ans.submittedBy}>{t('подано гаранту')} {fmtDate(ans.submittedAt)}</span>}
        {ans?.verified && <span className="tag ok">{t('верифіковано аудитором')}</span>}
        {(ans?.open ?? 0) > 0 && <span className="tag bad">{t('відкритих зауважень:')} {ans?.open}</span>}
        {canAssign ? (
          <span className="row" style={{ gap: 4 }}>
            
            {t('Відповідальний:')}
            <input list="people-f" style={{ width: 170 }} value={assignee} placeholder={t('не призначено')} onChange={(e) => setAssignee(e.target.value)} onBlur={() => void saveAssignee()} onKeyDown={(e) => e.key === 'Enter' && (e.target as HTMLInputElement).blur()} />
            <datalist id="people-f">{people.map((n) => <option key={n} value={n} />)}</datalist>
          </span>
        ) : (
          ans?.assignee && <span>{t('Відповідальний:')} {ans.assignee}</span>
        )}
      </div>
      {!canEdit && <div className="banner">{why}</div>}
      <textarea
        value={text}
        readOnly={!canEdit}
        onChange={(e) => change(e.target.value)}
        onBlur={() => dirty.current && void save(latest.current)}
        rows={numeric || isUrl ? 2 : node.fieldType === 'LONG' ? 14 : 8}
        placeholder={isUrl ? 'https://…' : numeric ? t('Число') : t('Текст самооцінювання…')}
      />
      <div className="row" style={{ marginTop: 6 }}>
        {!numeric && !isUrl && limit > 0 && <Counter length={length} limit={limit} />}
        <span className="small muted">{state === 'saved' ? t('Збережено') : state === 'saving' ? t('Збереження…') : t('Не збережено')}</span>
        <div className="grow" />
        {st?.transferred && <span className="tag ok">{t('перенесено')}</span>}
        {canEdit && isExec && !st?.ready && <button
          className={ans?.submittedAt ? '' : 'primary'}
          disabled={act.busy || (!ans?.submittedAt && (length === 0 || (limit > 0 && length > limit) || (unchecked && length > 0)))}
          title={t('Гарант отримає сповіщення; будь-яка зміна тексту скасовує подання')}
          onClick={() => void submit(!ans?.submittedAt)}
        >
          {ans?.submittedAt ? t('Відкликати подання') : t('Подати гаранту')}
        </button>}
        {canEdit && !isExec && <button
          className={st?.ready ? '' : 'primary'}
          disabled={act.busy || (!st?.ready && (length === 0 || (limit > 0 && length > limit) || (unchecked && length > 0)))}
          title={unchecked && length > 0 && !st?.ready ? t('Спершу підтвердьте, що перевірили чернетку від помічника') : undefined}
          onClick={() => void setReady(!st?.ready)}
        >
          {st?.ready ? t('Зняти «готово»') : ans?.submittedAt ? t('Прийняти й позначити готовим') : t('Позначити готовим')}
        </button>}
      </div>
      {saveErr && <Msg kind="err">{saveErr}</Msg>}
      {act.error && <Msg kind="err">{act.error}</Msg>}
      <GuidePanel code={node.code} hasText={length > 0} canPrompt={can('GET /api/prompt/{code}')} />
      <HistoryPanel code={node.code} count={ans?.versions ?? 0} canRestore={canEdit} textNow={text} onRestored={onUpdate} />
      {unchecked && length > 0 && (
        <div className="banner">
          <b>{t('Чернетка від помічника (з файлів ОП або доказів) — не перевірена.')}</b>  {t('Звірте кожне твердження з документами, виправте й лише тоді підтвердьте. Поки не підтверджено, поле не можна позначити готовим.')}
          <div style={{ marginTop: 6 }}>
            <button onClick={() => setUnchecked(false)}>{t('Я перевірив(ла) текст')}</button>
          </div>
        </div>
      )}

      <fieldset className="ro" disabled={!canEdit}>
        <EvidenceBlock node={node} view={view} onView={onView} />
      </fieldset>

      {canEdit && !numeric && !isUrl && (
        <>
          <h3>{t('Помічник (ШІ)')}</h3>
          <div className="row">
            <button
              className="primary"
              disabled={!!ai.busy || srcCount === 0}
              title={srcCount === 0 ? t('Спершу завантажте файли ОП на вкладці «Джерела ОП»') : t('Модель знайде в файлах ОП уривки до цього поля й запропонує чернетку. Вона нічого не вигадує, але перевірити текст потрібно.')}
              onClick={() => void aiActions.draft(node.code)}
            >
              
              {t('Заповнити з ОП')}
            </button>
            <button
              className="primary"
              disabled={!!ai.busy || evCount === 0}
              title={evCount === 0 ? t('Спершу додайте файл-доказ до цього поля в блоці «Докази й факти»') : t('Модель прочитає докази, додані до цього поля (DOCX, TXT, CSV, PDF із текстовим шаром), і запропонує чернетку. Вона нічого не вигадує, але перевірити текст потрібно.')}
              onClick={() => void aiActions.draft(node.code, 'evidence')}
            >
              {t('Заповнити з доказів')}
            </button>
            <button
              disabled={!!ai.busy || length === 0}
              title={t('Модель перевіряє текст щодо повноти й відповідності темі поля. Вона лише пропонує — рішення ваше.')}
              onClick={() => void aiActions.review(node.code, text)}
            >
              
              {t('Перевірити текст')}
            </button>
            {can('POST /api/ai/review2') && (
              <button
                disabled={!!ai.busy || length === 0}
                title={t('Той самий текст одночасно перевіряють локальна й хмарна модель; результати показано поруч. Текст надсилається в OpenAI.')}
                onClick={() => void aiActions.review2(node.code, text)}
              >
                {t('Друга думка (локальна + хмара)')}
              </button>
            )}
            <button
              disabled={!!ai.busy}
              title={t('Модель пропонує перелік пунктів, що варто розкрити в цьому полі.')}
              onClick={() => void aiActions.outline(node.code)}
            >
              
              {t('Запропонувати структуру')}
            </button>
            {ai.busy && <span className="small muted">{t('Модель працює (')}{{ review: t('перевірка тексту'), review2: t('друга думка'), outline: t('структура'), draft: t('чернетка з ОП'), factcheck: t('перевірка факту') }[ai.busy]}{t(')… можна переходити на інші поля, результат збережеться.')}</span>}
          </div>
          {ai.error && <Msg kind="err">{ai.error}</Msg>}
          {srcCount === 0 && <div className="small muted">{t('Для кнопки «Заповнити з ОП» завантажте файли на вкладці «Джерела ОП».')}</div>}
          {evCount === 0 && <div className="small muted">{t('Для кнопки «Заповнити з доказів» додайте файл-доказ до цього поля в блоці «Докази й факти».')}</div>}
          {can('POST /api/ai/chat') && <ChatPanel code={node.code} hasText={length > 0} onInsert={applyText} />}
          {draft && <DraftPanel draft={draft} hasText={length > 0} onApply={applyDraft} onClose={() => aiActions.closeDraft(node.code)} />}
          {review && (
            <div className="card" style={{ marginTop: 8 }}>
              <ReviewBody review={review} />
              <ViaTag via={review.via} />
              {ai.reviewedText !== text && <div className="small muted">{t('Текст у полі змінено після цієї перевірки.')}</div>}
              <div className="small muted">{t('Відповідь згенерована моделлю й може містити помилки. Перевіряйте.')}</div>
            </div>
          )}
          {opinion && <OpinionCard op={opinion} stale={ai.reviewedText !== text} />}
          {outline && (
            <div className="card" style={{ marginTop: 8 }}>
              <b>{t('Що варто розкрити')}</b>
              <List items={outline.points} />
              <ViaTag via={outline.via} />
              <div className="small muted">{t('Це підказка, а не готовий текст.')}</div>
            </div>
          )}
        </>
      )}
      {can('GET /api/comments') && <CommentsPanel code={node.code} onChanged={() => void reload()} />}
    </div>
  );
}

const UNCHECKED_KEY = 'akop.aiDraftUnchecked';

function readUnchecked(): Record<string, boolean> {
  try {
    return JSON.parse(window.localStorage.getItem(UNCHECKED_KEY) ?? '{}') as Record<string, boolean>;
  } catch {
    return {};
  }
}
const isUnchecked = (code: string): boolean => !!readUnchecked()[code];
function markUnchecked(code: string, on: boolean) {
  try {
    const m = readUnchecked();
    if (on) m[code] = true;
    else delete m[code];
    window.localStorage.setItem(UNCHECKED_KEY, JSON.stringify(m));
  } catch {
    /* сховище недоступне — позначка живе лише в цьому вікні */
  }
}

function DraftPanel({ draft, hasText, onApply, onClose }: { draft: DraftResult; hasText: boolean; onApply: (m: 'replace' | 'append') => void; onClose: () => void }) {
  const empty = draft.text === '';
  return (
    <div className="card" style={{ marginTop: 8 }}>
      <ViaTag via={draft.via} />
      {draft.noMatch ? (
        <b>{draft.from === 'evidence' ? t('У доданих доказах не знайшлося уривків, що стосуються цього поля.') : t('У завантажених файлах не знайшлося уривків, що стосуються цього поля.')}</b>
      ) : !draft.found && empty ? (
        <b>{t('Модель не знайшла в уривках відомостей для цього поля.')}</b>
      ) : empty ? (
        <b>{t('Чернетку вставлено в текст поля.')}</b>
      ) : (
        <>
          <b>{t('Запропонована чернетка')}</b>
          <p style={{ whiteSpace: 'pre-wrap' }}>{draft.text}</p>
          <div className="row">
            <button className="primary" onClick={() => onApply('replace')}>{hasText ? t('Замінити текст поля') : t('Вставити в поле')}</button>
            {hasText && <button onClick={() => onApply('append')}>{t('Додати в кінець')}</button>}
          </div>
        </>
      )}
      {draft.clipped && <div className="small muted">{t('Чернетку обрізано до ліміту поля.')}</div>}
      <List title={t('Чого бракує в документах')} items={draft.missing} />
      {draft.sources.length > 0 && (
        <details>
          <summary className="small">{t('Звідки взято (')}{draft.sources.length})</summary>
          {draft.sources.map((s) => (
            <div key={s.n} className="src small">
              <b>{s.doc}</b>
              {s.heading ? ` › ${s.heading}` : ''}
              {s.page ? t(' · с. {1}', s.page) : ''}
              <div className="muted">{s.snippet}</div>
            </div>
          ))}
        </details>
      )}
      <div className="small muted">{t('Згенеровано моделлю з уривків ваших файлів; можливі неточності. Остаточний текст — за гарантом.')}</div>
      <div style={{ marginTop: 6 }}><button onClick={onClose}>{t('Закрити')}</button></div>
    </div>
  );
}

/** Вердикт, зауваження, прогалини, пропозиції й ознаки суттєвих недоліків однієї перевірки. */
function ReviewBody({ review }: { review: Review }) {
  return (
    <>
      <b>{review.verdict === 'OK' ? t('✓ Суттєвих зауважень немає') : t('Є що доопрацювати')}</b>
      <List title={t('Зауваження')} items={(review.issues ?? []).map((i) => `${{ CRITICAL: '❗', MINOR: '•', INFO: 'ℹ️' }[i.severity] ?? '•'} ${i.message}`)} />
      <List title={t('Чого бракує')} items={review.missing} />
      <List title={t('Пропозиції')} items={review.suggestions} />
      {(review.risks ?? []).length > 0 && (
        <>
          <h3>{t('Можливі ознаки суттєвих недоліків (Перелік НАЗЯВО)')}</h3>
          <ul>
            {(review.risks ?? []).map((k) => (
              <li key={k.code}>
                <span className="tag bad">{k.code}</span> {k.text}
                {k.reason && <div className="small muted">{k.reason}</div>}
              </li>
            ))}
          </ul>
        </>
      )}
    </>
  );
}

/** Друга думка: дві відповіді поруч і підсумок розбіжностей за кодами недоліків. */
function OpinionCard({ op, stale }: { op: SecondOpinion; stale: boolean }) {
  const c = op.compare;
  const codes = (a: string[]) => a.map((k) => <span key={k} className="tag bad" style={{ marginRight: 4 }}>{k}</span>);
  const both = !!op.local.review && !!op.cloud.review;
  return (
    <div className="card" style={{ marginTop: 8 }} data-testid="opinion">
      <b>{t('Друга думка')}</b>
      {both && (
        <div className="small" style={{ margin: '6px 0' }}>
          {c.verdictsDiffer ? t('⚠ Вердикти моделей розходяться.') : t('Вердикти моделей збігаються.')}
          {c.commonRisks.length > 0 && <div>{t('Обидві бачать ознаки:')} {codes(c.commonRisks)}</div>}
          {c.onlyLocal.length > 0 && <div>{t('Лише локальна:')} {codes(c.onlyLocal)}</div>}
          {c.onlyCloud.length > 0 && <div>{t('Лише хмарна:')} {codes(c.onlyCloud)}</div>}
          {c.commonRisks.length + c.onlyLocal.length + c.onlyCloud.length === 0 && <div>{t('Ознак суттєвих недоліків жодна модель не назвала.')}</div>}
        </div>
      )}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(280px, 1fr))', gap: 12 }}>
        {[op.local, op.cloud].map((sd) => (
          <div key={sd.profile} className="guide-sub">
            <div className="small muted">{sd.profile === 'cloud' ? '☁ ' + t('Хмарна модель') : '⌂ ' + t('Локальна модель')}: {sd.model}</div>
            {sd.review ? <ReviewBody review={sd.review} /> : <Msg kind="err">{sd.error}</Msg>}
          </div>
        ))}
      </div>
      {stale && <div className="small muted">{t('Текст у полі змінено після цієї перевірки.')}</div>}
      <div className="small muted">{t('Розбіжності між моделями — привід перечитати текст самому; жодна з відповідей не є вироком.')}</div>
    </div>
  );
}

function List({ title, items }: { title?: string; items: string[] | null }) {
  if (!items || items.length === 0) return null;
  return (
    <>
      {title && <h3>{title}</h3>}
      <ul>
        {items.map((s, i) => (
          <li key={i}>{s}</li>
        ))}
      </ul>
    </>
  );
}
