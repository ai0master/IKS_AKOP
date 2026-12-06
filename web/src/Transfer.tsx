import { useCallback, useEffect, useRef, useState } from 'react';
import { api, fmtDate } from './api';
import type { AnswerUpdate, ProjectView, TransferPackage } from './types';
import { Counter, CopyButton, Msg, STATE_LABELS, useAction } from './ui';
import type { Tab } from './nav';
import { useCan, useMe } from './me';
import { EVIDENCE_ACCEPT } from './Facts';
import { t } from './i18n';

interface Props {
  view: ProjectView;
  onUpdate: (u: AnswerUpdate) => void;
  onView: (v: ProjectView) => void;
  onGo?: (t: Tab) => void;
}

/** Пакет перенесення: для кожного поля — текст, лічильник, «Копіювати», «Перенесено». */
export function Transfer({ view, onUpdate, onView, onGo }: Props) {
  const me = useMe();
  const can = useCan();
  const canMark = me.marksOpen && can('POST /api/answers/{code}/mark');
  const [pkg, setPkg] = useState<TransferPackage | null>(null);
  const [onlyOpen, setOnlyOpen] = useState(true);
  const load = useAction();
  const act = useAction();
  const [ref, setRef] = useState('');
  const proofRef = useRef<HTMLInputElement>(null);

  const reload = useCallback(() => void load.run(async () => setPkg(await api.transfer())), [load.run]);
  useEffect(reload, [reload]);

  const mark = (code: string, on: boolean) =>
    act.run(async () => {
      onUpdate(await api.setMark(code, on));
      setPkg(await api.transfer());
    });

  const p = view.project!;
  const canSubmit = pkg?.complete && !p.case.submission.recorded && p.case.state === 'READY_FOR_SUBMISSION' && can('POST /api/case/submission');

  return (
    <div className="page">
      <h2>{t('Перенесення в ЄДЕБО / НАЗЯВО')}</h2>
      <div className="muted small">
        
        {t('Скопіюйте текст кожного поля у відповідне поле форми й натисніть «Перенесено». Якщо потім змінити текст у застосунку, позначку буде знято.')}
      </div>
      {load.error && <Msg kind="err">{load.error}</Msg>}
      {act.error && <Msg kind="err">{act.error}</Msg>}
      {pkg && (
        <>
          <div className="card row">
            <b>{t('Перенесено')} {pkg.done}  {t('з')} {pkg.total}</b>
            <div className="bar grow"><i style={{ width: `${pkg.total ? (pkg.done / pkg.total) * 100 : 0}%` }} /></div>
            <label className="row small">
              <input type="checkbox" checked={onlyOpen} onChange={(e) => setOnlyOpen(e.target.checked)} />  {t('лише неперенесені')}
            </label>
          </div>

          {can('GET /api/package/{name}') && (
            <div className="card">
              <h3 style={{ marginTop: 0 }}>{t('Пакет файлів')}</h3>
              <div className="small muted" style={{ marginBottom: 6 }}>
                
                {t('Вивантаження для роботи поза застосунком: передачі аудиторам, архіву, підготовки до візиту експертів. Усе формується на цьому комп’ютері.')}
              </div>
              <div className="row">
                <a className="btnlink" href="/api/package/matrix.xlsx" title={t('Поля ВС, докази за критеріями, оцінки аудиту, запити ЕГ')}>{t('Матриця (XLSX)')}</a>
                <a className="btnlink" href="/api/package/evidence.zip" title={t('Файли доказів у папках за критеріями + матриця')}>{t('Докази за критеріями (ZIP)')}</a>
                <a className="btnlink" href="/api/package/draft.docx" title={t('Усі тексти полів і перелік доказів; чернетка, не офіційний документ')}>{t('Чернетка ВС (DOCX)')}</a>
                <a className="btnlink" href="/api/package/remarks.xlsx" title={t('Зауваження ЕГ і ГЕР та план заходів')}>{t('Зауваження (XLSX)')}</a>
              </div>
            </div>
          )}

          <div className="card">
            <h3 style={{ marginTop: 0 }}>{t('Подання')}</h3>
            {p.case.submission.recorded ? (
              <Msg kind="ok">{t('Подання зафіксовано')} {fmtDate(p.case.submission.at)}{p.case.submission.ref ? ` · ${p.case.submission.ref}` : ''}</Msg>
            ) : (
              <div className="row">
                <input placeholder={t('Номер/посилання на подання')} value={ref} onChange={(e) => setRef(e.target.value)} />
                <button
                  className="primary"
                  disabled={!canSubmit || act.busy}
                  title={canSubmit ? '' : t('Фіксація можлива, коли всі застосовні поля перенесено')}
                  onClick={() => void act.run(async () => onView(await api.recordSubmission(ref)))}
                >
                  
                  {t('Зафіксувати подання')}
                </button>
                {!pkg.complete && <span className="small muted">{t('спершу перенесіть усі поля')}</span>}
              </div>
            )}
            {!p.case.submission.recorded && p.case.state !== 'READY_FOR_SUBMISSION' && (
              <Msg kind="info">
                
                {t('Позначки «перенесено» і фіксація подання відкриваються у стані «Готово до подання» (після погодження). Зараз справа в стані «')}{STATE_LABELS[p.case.state]}{t('» — можна лише копіювати тексти.')}
                {onGo && <> <button className="linkbtn" onClick={() => onGo('overview')}>{t('До огляду справи')}</button></>}
              </Msg>
            )}
            {(p.case.submission.recorded || p.case.state === 'READY_FOR_SUBMISSION') && (
              <div style={{ marginTop: 8 }}>
                <div className="small muted">{t('Підтвердження подання (квитанція, скріншот, лист) — файл зберігається у справі й не видаляється:')}</div>
                {(p.case.evidence ?? []).filter((e) => e.purpose === 'SUBMISSION_PROOF').map((e) => (
                  <div key={e.id} className="small"><a href={`/api/evidence/${e.id}/file`}>{e.title}</a></div>
                ))}
                {can('POST /api/evidence/file') && p.case.submission.recorded && (
                  <div className="row" style={{ marginTop: 4 }}>
                    <input type="file" ref={proofRef} accept={EVIDENCE_ACCEPT} />
                    <button disabled={act.busy} onClick={() => void act.run(async () => {
                      const f = proofRef.current?.files?.[0];
                      if (!f) throw new Error(t('Оберіть файл'));
                      const fd = new FormData();
                      fd.append('file', f);
                      fd.append('purpose', 'SUBMISSION_PROOF');
                      onView(await api.addEvidenceFile(fd));
                      if (proofRef.current) proofRef.current.value = '';
                    })}>{t('Додати підтвердження')}</button>
                  </div>
                )}
              </div>
            )}
            {p.case.submission.recorded && <div className="small muted" style={{ marginTop: 6 }}>{t('Після фіксації подання позначки не змінюються. Оприлюднення ВС на сайті фіксується в «Огляді справи».')}</div>}
          </div>

          {pkg.rows.map((r) => {
            if (r.type === 'section') return <div key={r.code} className="tr-sec">{r.code}. {r.title} <span className="small muted">{r.count}</span></div>;
            if (r.type === 'group') return <div key={r.code} className="tr-grp">{r.code} {r.title}</div>;
            if (onlyOpen && r.transferred) return null;
            return (
              <div key={r.code} className={`tr-fld ${r.transferred ? 'done' : ''}`}>
                <div className="row">
                  <b>{r.code}</b>
                  <span className="grow">{r.title}</span>
                  {r.fieldType !== 'NUMERIC' && r.fieldType !== 'URL' && r.limit ? <Counter length={r.length ?? 0} limit={r.limit} /> : null}
                </div>
                {r.empty ? (
                  <div className="small muted">{t('Порожнє — потрібно заповнити на вкладці «Заповнення».')}</div>
                ) : (
                  <div className="tr-text">{r.text}</div>
                )}
                <div className="row">
                  <CopyButton text={r.text ?? ''} />
                  {r.transferred ? (
                    <button onClick={() => void mark(r.code, false)} disabled={act.busy || !canMark}>{t('Зняти позначку')}</button>
                  ) : (
                    <button className="primary" onClick={() => void mark(r.code, true)} disabled={act.busy || !canMark || !r.ready || r.over}
                      title={!canMark ? t('Позначки ставляться у стані «Готово до подання» гарантом або координатором') : !r.ready ? t('Спершу позначте поле готовим') : ''}>
                      
                      {t('Перенесено')}
                    </button>
                  )}
                  {!r.ready && !r.empty && <span className="tag warn">{t('не позначено готовим')}</span>}
                  {r.over && <span className="tag bad">{t('перевищено ліміт')}</span>}
                </div>
              </div>
            );
          })}
        </>
      )}
    </div>
  );
}
