import { useEffect, useState } from 'react';
import { api } from './api';
import type { AiStatus, MatrixResult, Profile, ProbeResult, Settings } from './types';
import { useCan } from './me';
import { CopyButton, Msg, useAction } from './ui';
import { t } from './i18n';

const DEFAULT_URL = { openai: 'http://127.0.0.1:1337/v1', ollama: 'http://127.0.0.1:11434' } as const;

const taskTitle = (task: string) =>
  ({ review: t('Перевірка тексту поля'), outline: t('План відповіді'), draft: t('Чернетка з файлів ОП'), syllabus: t('Аналіз РПНД'), factcheck: t('Перевірка фактів'), chat: t('Чат') }[task] ?? task);

export function SettingsTab({ ai, onChanged }: { ai: AiStatus | null; onChanged: () => void }) {
  const [set, setSet] = useState<Settings | null>(null);
  const [provider, setProvider] = useState<'openai' | 'ollama'>('openai');
  const [url, setUrl] = useState('');
  const [key, setKey] = useState('');
  const [model, setModel] = useState('');
  const act = useAction();
  const [saved, setSaved] = useState(false);
  const probe = useAction();
  const [probeRes, setProbeRes] = useState<ProbeResult | null>(null);
  const matrix = useAction();
  const [matrixRes, setMatrixRes] = useState<MatrixResult[] | null>(null);
  const [localAi, setLocalAi] = useState<AiStatus | null>(null);
  const [cloudAi, setCloudAi] = useState<AiStatus | null>(null);
  const [dataDir, setDataDir] = useState('');
  const can = useCan();
  const sw = useAction();
  const dirAct = useAction();

  // стан обох профілів — окремо від активного (той показує шапка)
  useEffect(() => {
    api.aiStatus('local').then(setLocalAi).catch(() => setLocalAi(null));
    api.aiStatus('cloud').then(setCloudAi).catch(() => setCloudAi(null));
  }, [ai, set?.cloudKeySet, set?.cloudModel]);
  useEffect(() => {
    api.about().then((a) => setDataDir(a.dataDir)).catch(() => undefined);
  }, []);

  useEffect(() => {
    api.settings().then((s) => {
      setSet(s);
      setProvider(s.provider);
      setUrl(s.baseUrl);
      setModel(s.model);
    }).catch(() => undefined);
  }, []);

  const models = localAi?.status.models ?? [];
  const jan = provider === 'openai';

  const changeProvider = (p: 'openai' | 'ollama') => {
    if (url === DEFAULT_URL[provider]) setUrl(DEFAULT_URL[p]);
    setProvider(p);
  };

  const save = (over?: { model?: string; clearKey?: boolean }) =>
    act.run(async () => {
      const m = over?.model ?? model;
      const s = await api.saveSettings({
        provider, baseUrl: url, model: m,
        apiKey: key || undefined, clearApiKey: over?.clearKey,
      });
      setSet(s);
      setModel(s.model);
      setKey('');
      setSaved(true);
      onChanged();
    });

  const pickModel = (m: string) => {
    setModel(m);
    setSaved(false);
    void save({ model: m }); // зміна моделі застосовується одразу
  };

  if (!set) return <div className="page muted">{t('Завантаження…')}</div>;

  return (
    <div className="page">
      <h2>{t('Мовні моделі')}</h2>
      <div className="card">
        <b>{t('Яку модель використовувати зараз')}</b>
        <div className="row" style={{ marginTop: 8, gap: 16, flexWrap: 'wrap' }}>
          {(['local', 'cloud'] as Profile[]).map((p) => {
            const off = p === 'cloud' && !set.cloudConfigured;
            return (
              <label key={p} style={{ opacity: off ? 0.55 : 1, cursor: off ? 'not-allowed' : 'pointer' }} title={off ? t('Спершу введіть ключ OpenAI і підтвердіть згоду нижче') : ''}>
                <input
                  type="radio" name="active" checked={set.active === p} disabled={off || sw.busy || !can('PUT /api/settings/active')}
                  onChange={() => void sw.run(async () => { setSet(await api.setActive(p)); onChanged(); })}
                />{' '}
                {p === 'local' ? t('Локальна (на цьому комп’ютері)') : t('Хмарна (OpenAI)')}
              </label>
            );
          })}
        </div>
        <div className="small muted" style={{ marginTop: 6 }}>
          {set.active === 'cloud'
            ? t('Зараз усі AI-запити (перевірка тексту, план, чернетка з джерел, перевірка фактів) надсилаються в OpenAI разом із відповідними уривками тексту.')
            : t('Зараз усі AI-запити обробляються локально: дані не залишають цей комп’ютер.')}
          {(set.fallback || Object.keys(set.routing ?? {}).length > 0) && ' ' + t('Діє гібридний режим: окремі завдання можуть іти в інший профіль (див. нижче).')}
        </div>
        {sw.error && <Msg kind="err">{sw.error}</Msg>}
      </div>

      <h3>{t('Гібридний режим')}</h3>
      <div className="card">
        <div className="small muted" style={{ marginBottom: 8 }}>
          {t('Можна використовувати обидві моделі одночасно: для кожного завдання вибрати, де його виконувати. «Лише локально» означає, що текст цього завдання не піде в хмару ні за яких обставин, навіть як резерв. Кнопка «Друга думка» у полі запускає локальну й хмарну модель разом.')}
        </div>
        <table className="tbl">
          <tbody>
            {(set.tasks ?? []).map((task) => (
              <tr key={task}>
                <td>{taskTitle(task)}</td>
                <td>
                  <select
                    value={set.routing?.[task] ?? ''}
                    disabled={sw.busy || !can('PUT /api/settings/hybrid')}
                    onChange={(e) => {
                      const r = { ...(set.routing ?? {}) };
                      if (e.target.value) r[task] = e.target.value as Profile;
                      else delete r[task];
                      void sw.run(async () => { setSet(await api.setHybrid(r, set.fallback)); onChanged(); });
                    }}
                  >
                    <option value="">{t('За вибором вище')}</option>
                    <option value="local">{t('Лише локально')}</option>
                    <option value="cloud" disabled={!set.cloudConfigured}>{t('Хмара OpenAI')}</option>
                  </select>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        <label style={{ display: 'block', marginTop: 8 }}>
          <input
            type="checkbox" checked={!!set.fallback} disabled={sw.busy || !can('PUT /api/settings/hybrid')}
            onChange={(e) => void sw.run(async () => { setSet(await api.setHybrid(set.routing ?? {}, e.target.checked)); onChanged(); })}
          />{' '}
          {t('Резерв: якщо основна модель не відповіла, спробувати іншу (хмара — лише для завдань, не закріплених за «Лише локально»)')}
        </label>
        {!set.cloudConfigured && <div className="small muted" style={{ marginTop: 6 }}>{t('Хмарні варіанти стануть доступними, коли нижче введено ключ OpenAI, вибрано модель і дано згоду.')}</div>}
      </div>

      <h3>{t('Локальна модель')}</h3>
      <div className="card">
        <div className="row">
          <label style={{ width: 130 }}>{t('Тип сервера')}</label>
          <select value={provider} onChange={(e) => changeProvider(e.target.value as 'openai' | 'ollama')}>
            <option value="openai">{t('Jan / OpenAI-сумісний (LM Studio, llama.cpp…)')}</option>
            <option value="ollama">Ollama</option>
          </select>
        </div>
        <div className="row" style={{ marginTop: 8 }}>
          <label style={{ width: 130 }}>{t('Адреса')}</label>
          <input className="grow" value={url} onChange={(e) => setUrl(e.target.value)} placeholder={DEFAULT_URL[provider]} />
        </div>
        {jan && (
          <div className="row" style={{ marginTop: 8 }}>
            <label style={{ width: 130 }}>{t('Ключ API')}</label>
            <input
              className="grow" type="password" autoComplete="off" value={key} onChange={(e) => setKey(e.target.value)}
              placeholder={set.apiKeySet ? t('ключ збережено (введіть новий, щоб замінити)') : t('ключ із Jan: Settings → Local API Server')}
            />
            {set.apiKeySet && <button className="danger" disabled={act.busy} onClick={() => void save({ clearKey: true })}>{t('Стерти')}</button>}
          </div>
        )}
        <div className="row" style={{ marginTop: 8 }}>
          <label style={{ width: 130 }}>{t('Модель')}</label>
          {models.length > 0 ? (
            <select className="grow" value={models.includes(model) ? model : ''} onChange={(e) => e.target.value && pickModel(e.target.value)}>
              <option value="">{t('— оберіть модель —')}</option>
              {models.map((m) => <option key={m} value={m}>{m}</option>)}
            </select>
          ) : (
            <input className="grow" value={model} onChange={(e) => setModel(e.target.value)} placeholder={t('назва моделі')} />
          )}
          <button onClick={onChanged}>{t('Оновити список')}</button>
        </div>
        <div className="row" style={{ marginTop: 10 }}>
          <button className="primary" disabled={act.busy} onClick={() => void save()}>{t('Зберегти')}</button>
          {saved && <span className="small muted">{t('Збережено')}</span>}
        </div>
        {act.error && <Msg kind="err">{act.error}</Msg>}
      </div>

      {localAi && (
        !localAi.status.running ? (
          <Msg kind="err">{localAi.status.error ?? t('Сервер недоступний.')}</Msg>
        ) : localAi.status.error ? (
          <Msg kind="err">{localAi.status.error}</Msg>
        ) : !localAi.model ? (
          <Msg kind="info">{t('Сервер працює. Доступних моделей:')} {models.length}{t('. Оберіть модель зі списку вище.')}</Msg>
        ) : !localAi.modelInstalled ? (
          <Msg kind="info">
            
            {t('Моделі «')}{localAi.model}{t('» немає на сервері.')}{' '}
            {jan ? t('Завантажте її в Jan (Hub) або оберіть іншу зі списку.') : <>{t('Виконайте')} <code>ollama pull {localAi.model}</code>  {t('або оберіть іншу.')}</>}
          </Msg>
        ) : (
          <Msg kind="ok">{t('Підключено. Модель:')} {localAi.model}{t('. Змінити модель можна в будь-який момент зі списку — вона застосовується одразу.')}</Msg>
        )
      )}

      {ai?.status.running && ai.model && (
        <div className="card">
          <div className="small muted" style={{ marginBottom: 6 }}>{t('Діагностика активної моделі:')} {ai.profile === 'cloud' ? t('хмарна (запити платні за тарифом OpenAI)') : t('локальна')}.</div>
          <div className="row">
            <button disabled={probe.busy} onClick={() => void probe.run(async () => { setProbeRes(null); setProbeRes(await api.aiProbe()); })}>
              
              {t('Перевірити модель')}
            </button>
            <span className="small muted">{probe.busy ? t('Модель відповідає… перший запит може тривати хвилину (завантаження моделі).') : t('Три короткі запити: звичайний, повторний і структурований.')}</span>
          </div>
          {probe.error && <Msg kind="err">{probe.error}</Msg>}
          {jan && ai.profile !== 'cloud' && (
            <div className="row" style={{ marginTop: 8 }}>
              <button disabled={matrix.busy} onClick={() => void matrix.run(async () => { setMatrixRes(null); setMatrixRes((await api.aiMatrix()).results); })}>
                
                {t('Розширена діагностика')}
              </button>
              <span className="small muted">{matrix.busy ? t('Виконую 28 мінімальних запитів… це може тривати кілька хвилин.') : t('28 мінімальних запитів (кожен експеримент двічі): показує, чи збій стабільний і від чого залежить.')}</span>
            </div>
          )}
          {matrix.error && <Msg kind="err">{matrix.error}</Msg>}
          {matrixRes && (
            <>
              <table style={{ width: '100%', borderCollapse: 'collapse', marginTop: 8 }}>
                <tbody>
                  {matrixRes.map((r) => (
                    <tr key={r.name} style={{ borderTop: '1px solid var(--line)' }}>
                      <td style={{ padding: '4px 6px' }}>{r.name}</td>
                      <td style={{ padding: '4px 6px', whiteSpace: 'nowrap', color: r.ok ? 'var(--ok)' : 'var(--bad)', fontWeight: 600 }}>{r.ok ? '✓' : '✗'} {r.millis}  {t('мс')}</td>
                      <td className="small" style={{ padding: '4px 6px', color: 'var(--bad)' }}>{r.error}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <div style={{ marginTop: 6 }}>
                <CopyButton label={t('Копіювати результат')} text={matrixRes.map((r) => t('{1} {2}мс {3}{4}', r.ok ? 'OK ' : 'ERR', r.millis, r.name, r.error ? ' — ' + r.error : '')).join('\n')} />
              </div>
            </>
          )}
          {probeRes && (
            <ul>
              {([[t('Звичайний запит'), probeRes.plain], [t('Повторний звичайний запит (стабільність)'), probeRes.repeat], [t('Структурований запит'), probeRes.structured]] as const).map(([label, pr]) => (
                <li key={label}>
                  {label}: {pr.ok ? <b style={{ color: 'var(--ok)' }}>✓ {pr.millis}  {t('мс')}{pr.text ? t(', відповідь: «{1}»', pr.text.slice(0, 60)) : ''}</b> : <b style={{ color: 'var(--bad)' }}>✗ {pr.millis}  {t('мс —')} {pr.error}</b>}
                </li>
              ))}
            </ul>
          )}
          {probeRes?.mode && probeRes.mode !== 'стандартний' && (
            <div className="small muted">{t('Сервер приймає лише нестандартну форму запиту — застосунок підібрав її автоматично:')} {probeRes.mode}.</div>
          )}
        </div>
      )}

      <CloudCard set={set} setSet={setSet} cloudAi={cloudAi} onChanged={onChanged} />

      {jan && (
        <div className="card">
          <b>{t('Як підключити Jan')}</b>
          <ol>
            <li>{t('У Jan завантажте модель (Hub) — для CPU й 16 ГБ підійдуть моделі 4–8 млрд параметрів у квантизації Q4.')}</li>
            <li>{t('Settings → Local API Server: задайте API Key (будь-який рядок), натисніть')} <b>Start Server</b>.</li>
            <li>{t('Тут вкажіть адресу')} <code>http://127.0.0.1:1337/v1</code>  {t('і той самий ключ, натисніть «Зберегти», потім оберіть модель.')}</li>
          </ol>
          <div className="small muted">{t('Якщо у списку немає моделей — запустіть модель у Jan. Запити йдуть лише на цей комп’ютер.')}</div>
        </div>
      )}

      <h3>{t('Папка даних')}</h3>
      <div className="card">
        <div className="small muted">{t('Чернетки, документи ОП, знімки версій, журнал і налаштування зберігаються тут, а не в папці програми. Тому видалення папки зі збіркою програми дані не стирає, а нова версія знаходить попередні чернетки. Це зроблено навмисно, щоб оновлення не губило роботу.')}</div>
        <div className="row" style={{ marginTop: 8 }}>
          <code className="grow" style={{ wordBreak: 'break-all' }}>{dataDir || '…'}</code>
          {dataDir && <CopyButton text={dataDir} label={t('Копіювати шлях')} />}
          {can('POST /api/data/open') && <button disabled={dirAct.busy} onClick={() => void dirAct.run(() => api.openDataDir())}>{t('Відкрити папку')}</button>}
        </div>
        {dirAct.error && <Msg kind="err">{dirAct.error}</Msg>}
        <div className="small muted" style={{ marginTop: 8 }}>
          
          {t('Щоб почати з чистого аркуша, закрийте програму й видаліть цю папку (спершу збережіть файл .akop з вкладки «Файл і журнал», якщо дані потрібні). Щоб тримати окремі дані для окремої збірки, запускайте її з параметром')} <code>{t('--data "шлях\\до\\папки"')}</code>.
        </div>
      </div>
    </div>
  );
}

function CloudCard({ set, setSet, cloudAi, onChanged }: { set: Settings; setSet: (s: Settings) => void; cloudAi: AiStatus | null; onChanged: () => void }) {
  const can = useCan();
  const [url, setUrl] = useState(set.cloudUrl);
  const [key, setKey] = useState('');
  const [model, setModel] = useState(set.cloudModel);
  const [consent, setConsent] = useState(set.cloudConsent);
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const models = cloudAi?.status.models ?? [];
  const editable = can('PUT /api/settings/cloud');

  const save = (over?: { model?: string; clearKey?: boolean; consent?: boolean }) =>
    act.run(async () => {
      const s = await api.saveCloud({
        baseUrl: url, model: over?.model ?? model, consent: over?.consent ?? consent,
        apiKey: key || undefined, clearApiKey: over?.clearKey,
      });
      setSet(s);
      setModel(s.cloudModel);
      setConsent(s.cloudConsent);
      setKey('');
      setSaved(true);
      onChanged();
    });

  return (
    <>
      <h3>{t('Хмарна модель (OpenAI)')}</h3>
      <div className="card">
        <div className="row">
          <label style={{ width: 130 }}>{t('Ключ API')}</label>
          <input
            className="grow" type="password" autoComplete="off" value={key} disabled={!editable} onChange={(e) => { setKey(e.target.value); setSaved(false); }}
            placeholder={set.cloudKeySet ? t('ключ збережено (введіть новий, щоб замінити)') : 'sk-… (platform.openai.com → API keys)'}
          />
          {set.cloudKeySet && editable && <button className="danger" disabled={act.busy} onClick={() => void save({ clearKey: true })}>{t('Стерти')}</button>}
        </div>
        <div className="row" style={{ marginTop: 8 }}>
          <label style={{ width: 130 }}>{t('Модель')}</label>
          {models.length > 0 ? (
            <select className="grow" value={models.includes(model) ? model : ''} disabled={!editable} onChange={(e) => { if (e.target.value) { setModel(e.target.value); void save({ model: e.target.value }); } }}>
              <option value="">{t('— оберіть модель —')}</option>
              {models.map((m) => <option key={m} value={m}>{m}</option>)}
            </select>
          ) : (
            <input className="grow" value={model} disabled={!editable} onChange={(e) => { setModel(e.target.value); setSaved(false); }} placeholder={t('напр. gpt-4o-mini (список з’явиться після введення ключа)')} />
          )}
        </div>
        <details style={{ marginTop: 8 }}>
          <summary className="small muted">{t('Адреса API (змінюйте лише для сумісного хмарного сервісу)')}</summary>
          <div className="row" style={{ marginTop: 6 }}>
            <label style={{ width: 130 }}>{t('Адреса')}</label>
            <input className="grow" value={url} disabled={!editable} onChange={(e) => { setUrl(e.target.value); setSaved(false); }} placeholder="https://api.openai.com/v1" />
          </div>
        </details>
        <label style={{ display: 'block', marginTop: 10 }}>
          <input type="checkbox" checked={consent} disabled={!editable} onChange={(e) => { setConsent(e.target.checked); setSaved(false); }} />{' '}
          <b>{t('Погоджуюсь передавати тексти в OpenAI.')}</b>
        </label>
        <div className="small muted" style={{ marginLeft: 22 }}>
          
          {t('Під час AI-запитів в OpenAI надсилаються текст поля, що перевіряється, формулювання підкритерію та уривки з ваших документів (джерела ОП, докази). Не вмикайте хмару для документів із персональними даними чи службовою інформацією, якщо це суперечить правилам закладу. Запити платні за тарифами вашого акаунта OpenAI.')}
        </div>
        <div className="small muted" style={{ marginLeft: 22, marginTop: 4 }}>
          
          {t('Ключ зберігається лише у файлі налаштувань на цьому комп’ютері й не повертається в інтерфейс.')}
        </div>
        <div className="row" style={{ marginTop: 10 }}>
          <button className="primary" disabled={act.busy || !editable} onClick={() => void save()}>{t('Зберегти')}</button>
          {saved && <span className="small muted">{t('Збережено')}</span>}
        </div>
        {act.error && <Msg kind="err">{act.error}</Msg>}
      </div>
      {cloudAi && set.cloudKeySet && (
        !cloudAi.status.running ? <Msg kind="err">{cloudAi.status.error ?? t('OpenAI недоступний.')}</Msg>
          : cloudAi.status.error ? <Msg kind="err">{cloudAi.status.error}</Msg>
          : !set.cloudConsent ? <Msg kind="info">{t('Ключ прийнято. Щоб користуватися хмарою, підтвердіть згоду й натисніть «Зберегти».')}</Msg>
          : !cloudAi.model ? <Msg kind="info">{t('Ключ прийнято. Оберіть модель зі списку.')}</Msg>
          : !cloudAi.modelInstalled ? <Msg kind="info">{t('Моделі «')}{cloudAi.model}{t('» немає у вашому акаунті OpenAI: оберіть іншу зі списку.')}</Msg>
          : <Msg kind="ok">{t('OpenAI підключено. Модель:')} {cloudAi.model}{t('. Щоб працювати через хмару, оберіть «Хмарна» зверху.')}</Msg>
      )}
    </>
  );
}
