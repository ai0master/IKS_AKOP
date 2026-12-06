import { useState } from 'react';
import { api, fmtDate } from './api';
import type { Me, ProjectView, ReadinessReport } from './types';
import type { Tab } from './nav';
import { LEVELS, Msg, STATE_LABELS, useAction } from './ui';
import { ROLE } from './me';
import { t } from './i18n';

const FLOW = ['DRAFT', 'SELF_ASSESSMENT', 'INTERNAL_AUDIT', 'APPROVAL_PENDING', 'READY_FOR_SUBMISSION', 'EXTERNAL_REVIEW', 'POST_ACCREDITATION', 'ARCHIVED'];

/** Підказки «що робити зараз» за роллю й станом справи (за посібником користувачів, док. 11). */
const GUIDE: Record<string, Record<string, string>> = {
  GUARANTOR: {
    DRAFT: t('Призначте виконавців на вкладці «Мої задачі», внесіть тексти й докази. Коли готові розпочати — перейдіть у «Самооцінювання».'),
    SELF_ASSESSMENT: t('Заповніть поля, додайте докази й позначте тексти готовими. Коли всі 74 поля готові — передайте справу на внутрішню перевірку.'),
    INTERNAL_AUDIT: t('Тексти заблоковані для змін. Аудитор перевіряє поля й залишає зауваження. Коли всі поля верифіковано — передайте справу на затвердження.'),
    REVISION_REQUIRED: t('Опрацюйте зауваження аудитора: виправте текст або доказ (чи доручіть виконавцю), відповідайте на зауваження, поверніть поля «готовими» й поверніть справу на перевірку.'),
    APPROVAL_PENDING: t('Йде внутрішнє погодження: завідувач кафедри → декан → відділ якості → проректор. Стежте за кроками на вкладці «Погодження».'),
    READY_FOR_SUBMISSION: t('Створено знімок. Перенесіть кожне поле в НАЗЯВО (вкладка «Перенесення»), поставте «перенесено» й зафіксуйте подання.'),
    EXTERNAL_REVIEW: t('Подання зафіксовано. Оприлюдніть ВС на сайті ЗВО й зафіксуйте посилання нижче. Рішення про акредитацію внесе координатор.'),
    POST_ACCREDITATION: t('Виконуйте план заходів за зауваженнями експертів (вкладка «Експертиза і план»).'),
    ARCHIVED: t('Справу архівовано — лише перегляд.'),
  },
  EXECUTOR: {
    DRAFT: t('Відкрийте «Мої задачі», допишіть призначені вам поля, додайте докази й передайте гаранту на перевірку.'),
    SELF_ASSESSMENT: t('Допишіть призначені вам поля, додайте докази й натисніть «Передати гаранту на перевірку».'),
    INTERNAL_AUDIT: t('Справа на внутрішній перевірці — тексти не змінюються. Слідкуйте за зауваженнями до своїх полів.'),
    REVISION_REQUIRED: t('Виправте поля, до яких є зауваження (вони відкриті для змін), відповідайте в коментарях і знову передайте гаранту.'),
    '*': t('Справа вийшла зі стадії підготовки текстів — ваші поля лише для перегляду.'),
  },
  AUDITOR: {
    INTERNAL_AUDIT: t('Перевірте кожне поле: повнота тексту, наявність і чинність доказів, працездатність посилань. Додайте зауваження або верифікуйте поле. Якщо є критичні зауваження — поверніть справу на доопрацювання.'),
    '*': t('Перевірка відбувається в стані «Внутрішня перевірка». Зараз можна переглядати поля й зауваження.'),
  },
  HEAD: {
    APPROVAL_PENDING: t('Відкрийте «Погодження»: якщо поточний крок — ваш, погодьте або відхиліть із коментарем.'),
    '*': t('Ви погоджуєте справу на своїх кроках маршруту. Зараз справа поза цим етапом — доступний перегляд.'),
  },
  QUALITY: {
    DRAFT: t('Ініціюйте роботу: передайте справу в «Самооцінювання», встановіть контрольні терміни.'),
    SELF_ASSESSMENT: t('Стежте за готовністю полів; коли гарант завершить — запустіть внутрішню перевірку й призначте аудитора.'),
    INTERNAL_AUDIT: t('Контролюйте усунення критичних зауважень. Після верифікації всіх полів справу передають на затвердження.'),
    REVISION_REQUIRED: t('Слідкуйте, щоб гарант опрацював зауваження й повернув справу на перевірку.'),
    APPROVAL_PENDING: t('Ваш крок — «Відділ якості». Решту кроків погоджують керівники.'),
    READY_FOR_SUBMISSION: t('Якщо знайдено помилку до подання — поверніть справу на доопрацювання з причиною. Інакше гарант переносить поля в НАЗЯВО.'),
    EXTERNAL_REVIEW: t('Після зовнішньої експертизи внесіть рішення про акредитацію (форма нижче).'),
    POST_ACCREDITATION: t('Ведіть план пост-акредитаційних заходів. Коли пункти виконано — архівуйте справу.'),
    ARCHIVED: t('Справу архівовано — лише перегляд.'),
  },
  ADMIN: { '*': t('Ви налаштовуєте систему й бачите журнал безпеки. Зміст справи й погодження — не ваша зона; у разі потреби скористайтеся правами координатора.') },
  EXPERT: { '*': t('Ви бачите лише верифіковані матеріали справи. Змінювати нічого не можна.') },
};

const guideFor = (role: string, state: string): string => GUIDE[role]?.[state] ?? GUIDE[role]?.['*'] ?? '';

interface Props {
  me: Me;
  view: ProjectView;
  badge: ReadinessReport | null;
  onGo: (t: Tab, field?: string) => void;
  onView: (v: ProjectView) => void;
}

export function Overview({ me, view, badge, onGo, onView }: Props) {
  const p = view.project!;
  const st = p.case.state;
  const answers = Object.values(view.answers ?? {});
  const total = answers.length;
  const ready = answers.filter((a) => a.status.ready).length;
  const verified = answers.filter((a) => a.verified).length;
  const unassigned = answers.filter((a) => !a.assignee).length;
  const mine = answers.filter((a) => a.assignee && me.name && a.assignee.toLowerCase() === me.name.toLowerCase());
  const openComments = (p.case.comments ?? []).filter((c) => c.status === 'OPEN' && c.kind !== 'COMMENT').length;
  const act = useAction();
  const [reason, setReason] = useState('');
  const [pub, setPub] = useState('');
  const [dec, setDec] = useState('');
  const needReason = st === 'READY_FOR_SUBMISSION' || st === 'POST_ACCREDITATION';
  const inFlow = FLOW.indexOf(st === 'REVISION_REQUIRED' ? 'INTERNAL_AUDIT' : st);

  const todo: { text: string; go?: () => void; label?: string; cls?: string }[] = [];
  if (me.role === ROLE.executor) {
    const notReady = mine.filter((a) => !a.status.ready).length;
    todo.push({ text: t('Призначено вам полів: {1}, з них не передано гаранту: {2}', mine.length, notReady), go: () => onGo('tasks'), label: t('Мої задачі'), cls: notReady ? 'warn' : 'ok' });
    const withOpen = mine.filter((a) => (a.open ?? 0) > 0).length;
    if (withOpen) todo.push({ text: t('Зауваження до ваших полів: {1}', withOpen), go: () => onGo('audit'), label: t('Відкрити'), cls: 'bad' });
  }
  if ([ROLE.guarantor, ROLE.quality, ROLE.admin].includes(me.role as never)) {
    if (unassigned > 0 && st !== 'ARCHIVED') todo.push({ text: t('Полів без відповідального виконавця: {1} з {2} (можна залишити собі)', unassigned, total), go: () => onGo('tasks'), label: t('Призначити'), cls: '' });
    todo.push({ text: t('Полів, готових до перевірки: {1} з {2}', ready, total), go: () => onGo('fill'), label: t('Заповнення'), cls: ready === total ? 'ok' : 'warn' });
  }
  if (me.role === ROLE.auditor) {
    const toCheck = answers.filter((a) => a.status.ready && !a.verified).length;
    todo.push({ text: t('Полів до перевірки: {1}, верифіковано: {2} з {3}, відкритих зауважень: {4}', toCheck, verified, total, openComments), go: () => onGo('audit'), label: t('Аудит'), cls: toCheck ? 'warn' : 'ok' });
  }
  if (me.canApprove && me.currentStep) todo.push({ text: t('Очікує вашого рішення: крок {1} «{2}»', me.currentStep.n, me.currentStep.title), go: () => onGo('approval'), label: t('Погодження'), cls: 'bad' });
  if (badge && badge.blockers > 0 && [ROLE.guarantor, ROLE.quality, ROLE.auditor].includes(me.role as never)) {
    todo.push({ text: t('Блокуючих проблем до подання: {1}', badge.blockers), go: () => onGo('readiness'), label: t('Готовність'), cls: 'bad' });
  }
  if (st === 'READY_FOR_SUBMISSION' && me.marksOpen && [ROLE.guarantor, ROLE.quality].includes(me.role as never)) {
    todo.push({ text: t('Перенесено в НАЗЯВО: {1} з {2}', view.transfer?.done ?? 0, view.transfer?.total ?? 0), go: () => onGo('transfer'), label: t('Перенесення'), cls: 'warn' });
  }

  const tr = me.transitions.filter((tx) => !tx.auto);
  const autos = me.transitions.filter((tx) => tx.auto);
  const canPub = me.allow.includes('POST /api/case/publication') && p.case.submission.recorded && !p.case.publication.recorded;
  const canDec = me.allow.includes('POST /api/case/decision') && st === 'EXTERNAL_REVIEW';

  return (
    <div className="page wide">
      <div className="card">
        <div className="row">
          <h2 style={{ margin: 0 }}>{p.program.name}</h2>
          <span className="tag">{LEVELS[p.program.level] ?? p.program.level}</span>
          {p.program.edboId && <span className="small muted">{t('ЄДЕБО')} {p.program.edboId}</span>}
          <div className="grow" />
          <span className="small muted">{t('зміна стану:')} {fmtDate(p.case.stateAt)}</span>
        </div>
        <div className="stepper" aria-label={t('Етапи справи')}>
          {FLOW.map((s, i) => (
            <div key={s} className={`step ${i < inFlow ? 'past' : ''} ${i === inFlow ? 'now' : ''}`}>
              <span className="n">{i < inFlow ? '✓' : i + 1}</span>
              <span className="lbl">{STATE_LABELS[s]}</span>
            </div>
          ))}
        </div>
        {st === 'REVISION_REQUIRED' && <Msg kind="err">{t('Справу повернуто на доопрацювання — після виправлень її знову передають на внутрішню перевірку.')}</Msg>}
      </div>

      <div className="card">
        <h3 style={{ marginTop: 0 }}>{t('Що робити зараз')} <span className="tag">{me.roles.find((r) => r.id === me.role)?.short}</span></h3>
        <div style={{ marginBottom: 8 }}>{guideFor(me.role, st)}</div>
        {todo.map((tx, i) => (
          <div key={i} className="rd-row">
            <span className={`tag ${tx.cls ?? ''}`}>●</span>
            <span className="grow">{tx.text}</span>
            {tx.go && <button onClick={tx.go}>{tx.label}</button>}
          </div>
        ))}
      </div>

      <div className="card">
        <h3 style={{ marginTop: 0 }}>{t('Наступний крок справи')}</h3>
        {tr.length === 0 && autos.length === 0 && <div className="small muted">{t('З цього стану переходів немає.')}</div>}
        {needReason && tr.some((tx) => tx.allowed) && (
          <input style={{ width: '100%', marginBottom: 8 }} placeholder={st === 'POST_ACCREDITATION' ? t('Коментар координатора (потрібен, якщо в плані лишились невиконані пункти)') : t('Причина повернення на доопрацювання (обов’язково)')} value={reason} onChange={(e) => setReason(e.target.value)} />
        )}
        {tr.map((tx) => (
          <div key={tx.to} className="trn">
            <div className="row">
              <button className={tx.allowed && tx.blockers.length === 0 ? 'primary' : ''} disabled={act.busy || !tx.allowed || tx.blockers.length > 0}
                onClick={() => void act.run(async () => { onView(await api.setState(tx.to, reason)); setReason(''); })}>
                → {STATE_LABELS[tx.to]}
              </button>
              {!tx.allowed && <span className="small muted">{t('виконує:')} {tx.who.join(', ')}</span>}
            </div>
            {tx.allowed && tx.blockers.length > 0 && (
              <ul className="blk">{tx.blockers.map((b, i) => <li key={i}>{b}</li>)}</ul>
            )}
          </div>
        ))}
        {autos.map((tx) => (
          <div key={tx.to} className="trn small muted">
            → {STATE_LABELS[tx.to]}: {{ submission: t('виконується фіксацією подання (вкладка «Перенесення»)'), approval: t('виконується маршрутом погодження'), decision: t('виконується внесенням рішення про акредитацію') }[tx.auto!]}{t('; виконують:')} {tx.who.join(', ')}.
            {tx.auto === 'submission' && me.allow.includes('GET /api/transfer') && <> <button className="linkbtn" onClick={() => onGo('transfer')}>{t('Перейти')}</button></>}
            {tx.auto === 'approval' && <> <button className="linkbtn" onClick={() => onGo('approval')}>{t('Перейти')}</button></>}
          </div>
        ))}
        {act.error && <Msg kind="err">{act.error}</Msg>}
      </div>

      {(canPub || p.case.publication.recorded || p.case.submission.recorded) && (
        <div className="card">
          <h3 style={{ marginTop: 0 }}>{t('Подання й оприлюднення')}</h3>
          <div>{t('Подання в НАЗЯВО:')} <b>{p.case.submission.recorded ? t('зафіксовано {1} · {2}', fmtDate(p.case.submission.at), p.case.submission.ref ?? '') : t('ще ні')}</b></div>
          {p.case.publication.recorded ? (
            <div>{t('Оприлюднення ВС на сайті:')} <b>{fmtDate(p.case.publication.at)}</b> · <a href={p.case.publication.url} target="_blank" rel="noreferrer">{p.case.publication.url}</a></div>
          ) : canPub ? (
            <div className="row" style={{ marginTop: 6 }}>
              <input className="grow" placeholder={t('Посилання на сторінку сайту ЗВО, де оприлюднено ВС')} value={pub} onChange={(e) => setPub(e.target.value)} />
              <button className="primary" disabled={act.busy || !pub.trim()} onClick={() => void act.run(async () => { onView(await api.publication(pub.trim())); setPub(''); })}>{t('Зафіксувати публікацію')}</button>
            </div>
          ) : (
            <div className="small muted">{t('Оприлюднення ще не зафіксовано.')}</div>
          )}
          {p.case.decision.recorded && <div style={{ marginTop: 6 }}>{t('Рішення про акредитацію (')}{fmtDate(p.case.decision.at)}): <b>{p.case.decision.text}</b></div>}
        </div>
      )}

      {canDec && (
        <div className="card">
          <h3 style={{ marginTop: 0 }}>{t('Рішення про акредитацію')}</h3>
          <textarea rows={3} placeholder={t('Рішення (наприклад: акредитувати на 5 років / умовна акредитація…)')} value={dec} onChange={(e) => setDec(e.target.value)} />
          <div className="row" style={{ marginTop: 6 }}>
            <button className="primary" disabled={act.busy || !dec.trim()} onClick={() => void act.run(async () => { onView(await api.decision(dec.trim())); setDec(''); })}>{t('Внести рішення')}</button>
            <span className="small muted">{t('Справа перейде в стан «Після акредитації».')}</span>
          </div>
        </div>
      )}

      <div className="card">
        <h3 style={{ marginTop: 0 }}>{t('Показники')}</h3>
        <Meter label={t('Заповнено')} a={view.totals?.filled ?? 0} b={total} />
        <Meter label={t('Готово до перевірки')} a={ready} b={total} />
        <Meter label={t('Верифіковано аудитором')} a={verified} b={total} />
        <Meter label={t('Перенесено в НАЗЯВО')} a={view.transfer?.done ?? 0} b={view.transfer?.total ?? total} />
        <div className="small muted" style={{ marginTop: 6 }}>{t('Відкритих зауважень:')} {openComments}{badge ? t(' · блокуючих проблем готовності: {1}', badge.blockers) : ''}</div>
      </div>
    </div>
  );
}

function Meter({ label, a, b }: { label: string; a: number; b: number }) {
  return (
    <div className="meter">
      <span className="small">{label}</span>
      <div className="bar"><i style={{ width: `${b ? (a / b) * 100 : 0}%` }} /></div>
      <span className="small muted">{a}/{b}</span>
    </div>
  );
}
