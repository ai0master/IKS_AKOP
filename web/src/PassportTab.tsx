import { useEffect, useState } from 'react';
import { api } from './api';
import type { Passport, ProjectView } from './types';
import { Msg, useAction } from './ui';
import { useMe } from './me';
import { t } from './i18n';

const ACCR: Record<string, string> = {
  '': t('— не вказано —'), PRIMARY: t('Первинна'), REGULAR: t('Чергова'), EXTRAORDINARY: t('Позачергова'), REPEAT: t('Повторна'),
};
const STATUS: Record<string, string> = {
  '': t('— не вказано —'), ACTIVE: t('Діюча'), DESIGN: t('Розробляється'), IN_ACCREDITATION: t('На акредитації'), CLOSED: t('Закрита'),
};
const DATES: { id: string; title: string; hint: string }[] = [
  { id: 'kd-fill', title: t('Початок заповнення ВС'), hint: t('За тиждень до цієї дати з’явиться нагадування перевірити дані ОП у ЄДЕБО') },
  { id: 'kd-selfend', title: t('Завершення самооцінювання'), hint: '' },
  { id: 'kd-audit', title: t('Початок внутрішнього аудиту'), hint: '' },
  { id: 'kd-approval', title: t('Фінальне погодження'), hint: '' },
  { id: 'kd-submit', title: t('Граничний термін подання ВС у НАЗЯВО'), hint: '' },
];

const EMPTY: Passport = {
  accrType: '', year: '', specialty: '', field: '', form: '', language: '', department: '', faculty: '', guarantor: '', contact: '', status: '',
};

export function PassportTab({ view, onView }: { view: ProjectView; onView: (v: ProjectView) => void }) {
  const me = useMe();
  const p = view.project!;
  const can = me.allow.includes('PUT /api/passport');
  const [pp, setPp] = useState<Passport>({ ...EMPTY, ...(p.case.passport ?? {}) });
  const [dates, setDates] = useState<Record<string, string>>(view.keyDates ?? {});
  const [aud, setAud] = useState('');
  const act = useAction();
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    setPp({ ...EMPTY, ...(p.case.passport ?? {}) });
    setDates(view.keyDates ?? {});
  }, [p.case.passport, view.keyDates]);

  const set = (k: keyof Passport, v: string) => {
    setSaved(false);
    setPp((x) => ({ ...x, [k]: v }));
  };
  const save = () =>
    act.run(async () => {
      onView(await api.putPassport(pp, dates));
      setSaved(true);
    });
  const auditors = (p.case.auditors ?? []).filter((a) => !a.removed);
  const txt = (k: keyof Passport, label: string, ph = '') => (
    <label className="fld2">
      <span className="small muted">{label}</span>
      <input value={pp[k] ?? ''} placeholder={ph} onChange={(e) => set(k, e.target.value)} disabled={!can} />
    </label>
  );

  return (
    <div className="page">
      <h2>{t('Паспорт освітньої програми')}</h2>
      <div className="small muted" style={{ marginBottom: 8 }}>
        
        {t('Назва, рівень і ID ЄДЕБО задаються під час створення справи:')} {p.program.name} · {p.program.level}{p.program.edboId ? ` · ID ${p.program.edboId}` : ''}.
      </div>
      <div className="card">
        <div className="grid2">
          <label className="fld2">
            <span className="small muted">{t('Тип акредитації')}</span>
            <select value={pp.accrType} onChange={(e) => set('accrType', e.target.value)} disabled={!can}>
              {Object.entries(ACCR).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
            </select>
          </label>
          <label className="fld2">
            <span className="small muted">{t('Статус ОП')}</span>
            <select value={pp.status} onChange={(e) => set('status', e.target.value)} disabled={!can}>
              {Object.entries(STATUS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
            </select>
          </label>
          {txt('year', t('Навчальний рік акредитації'), '2026/2027')}
          {txt('specialty', t('Спеціальність'))}
          {txt('field', t('Галузь знань'))}
          {txt('form', t('Форма здобуття освіти'))}
          {txt('language', t('Мова навчання'))}
          {txt('faculty', t('Факультет'))}
          {txt('department', t('Кафедра / випускова структура'))}
          {txt('guarantor', t('Гарант ОП'))}
          {txt('contact', t('Контакти (e-mail, телефон)'))}
        </div>
      </div>

      <h3>{t('Ключові дати кампанії')}</h3>
      <div className="card">
        {DATES.map((d) => (
          <div className="row" key={d.id} style={{ marginBottom: 6 }}>
            <span style={{ minWidth: 300 }}>{d.title}</span>
            <input type="date" value={dates[d.id] ?? ''} disabled={!can} onChange={(e) => { setSaved(false); setDates((x) => ({ ...x, [d.id]: e.target.value })); }} />
            {d.hint && <span className="small muted">{d.hint}</span>}
          </div>
        ))}
        <div className="small muted">{t('Дати мають іти за порядком. Вони потрапляють у «Терміни» й у файл календаря (.ics).')}</div>
      </div>

      {can && (
        <div className="row">
          <button className="primary" disabled={act.busy} onClick={() => void save()}>{t('Зберегти паспорт і дати')}</button>
          {saved && <span className="tag ok">{t('збережено')}</span>}
        </div>
      )}
      {act.error && <Msg kind="err">{act.error}</Msg>}

      <h3>{t('Внутрішні аудитори справи')}</h3>
      <div className="card">
        {auditors.length === 0 && <div className="small muted">{t('Аудиторів не призначено: перевіряти може будь-хто з роллю «Аудитор». Призначте — і верифікувати та оцінювати зможуть лише названі.')}</div>}
        {auditors.map((a) => (
          <div className="row" key={a.name}>
            <b>{a.name}</b>
            <span className="small muted">{t('призначено')} {a.at.slice(0, 10)}</span>
            {me.allow.includes('POST /api/auditors') && (
              <button className="link" onClick={() => void act.run(async () => onView(await api.setAuditor(a.name, false)))}>{t('зняти')}</button>
            )}
          </div>
        ))}
        {me.allow.includes('POST /api/auditors') && (
          <div className="row" style={{ marginTop: 8 }}>
            <input placeholder={t('Прізвище та ініціали')} value={aud} onChange={(e) => setAud(e.target.value)} />
            <button disabled={act.busy || !aud.trim()} onClick={() => void act.run(async () => { onView(await api.setAuditor(aud, true)); setAud(''); })}>{t('Призначити')}</button>
          </div>
        )}
        <div className="small muted" style={{ marginTop: 6 }}>{t('Ім’я має збігатися з тим, яке аудитор вказав у налаштуваннях ролі (регістр і зайві пробіли не важливі).')}</div>
      </div>
    </div>
  );
}
