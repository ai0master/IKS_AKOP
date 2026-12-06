import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from './api';
import type { AiStatus, AnswerUpdate, Framework, FNode, Me, ProjectView, ReadinessReport } from './types';
import { Msg, errText } from './ui';
import { Fill } from './Fill';
import { Transfer } from './Transfer';
import { Evidence } from './Evidence';
import { ProjectTab, Welcome } from './ProjectTab';
import { SettingsTab } from './SettingsTab';
import { SourcesTab } from './SourcesTab';
import { RemarksTab } from './RemarksTab';
import { ReadinessTab } from './ReadinessTab';
import { VersionsTab } from './VersionsTab';
import { CalendarTab } from './CalendarTab';
import { MatrixTab } from './MatrixTab';
import { Overview } from './Overview';
import { TasksTab } from './TasksTab';
import { AuditTab } from './AuditTab';
import { ApprovalTab } from './ApprovalTab';
import { SecurityTab } from './SecurityTab';
import { PassportTab } from './PassportTab';
import { LibraryTab } from './LibraryTab';
import { SyllabusTab } from './SyllabusTab';
import { Notifications } from './Notifications';
import { RolePicker } from './RolePicker';
import { Sidebar } from './Sidebar';
import { MeCtx } from './me';
import { NAV, navAllowed, goField } from './nav';
import type { Tab } from './nav';
import { setViewSink } from './aiStore';
import { t, getLang } from './i18n';

const COLLAPSE_KEY = 'akop.navCollapsed';

function loadCollapsed(): boolean {
  try {
    const v = window.localStorage.getItem(COLLAPSE_KEY);
    if (v !== null) return v === '1';
  } catch {
    /* сховище недоступне */
  }
  return window.innerWidth < 1000;
}

export function App() {
  const [fw, setFw] = useState<Framework | null>(null);
  const [view, setView] = useState<ProjectView | null>(null);
  const [me, setMe] = useState<Me | null>(null);
  const [fatal, setFatal] = useState('');
  const [tab, setTab] = useState<Tab>('overview');
  const [ai, setAi] = useState<AiStatus | null>(null);
  const [build, setBuild] = useState('');
  const [badge, setBadge] = useState<ReadinessReport | null>(null);
  const [picking, setPicking] = useState(false);
  const [collapsed, setCollapsed] = useState(loadCollapsed);

  const refreshAi = useCallback(() => {
    api.aiStatus().then(setAi).catch(() => setAi(null));
  }, []);
  const refreshMe = useCallback(async () => {
    setMe(await api.me());
  }, []);

  useEffect(() => {
    Promise.all([api.framework(), api.project(), api.me()])
      .then(([f, v, m]) => {
        setFw(f);
        setView(v);
        setMe(m);
        const home = m.roles.find((r) => r.id === m.role)?.home as Tab | undefined;
        if (m.chosen && home) setTab(home);
      })
      .catch((e) => setFatal(errText(e)));
    api.about().then((a) => setBuild(a.build)).catch(() => undefined);
    refreshAi();
  }, [refreshAi]);

  const revision = view?.project?.revision;
  const allow = me?.allow.join('|');
  useEffect(() => {
    if (revision === undefined) return;
    refreshMe().catch(() => undefined);
    if (me?.allow.includes('GET /api/readiness')) api.readiness().then(setBadge).catch(() => undefined);
    else setBadge(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [revision, allow]);

  const go = useCallback((t: Tab, field?: string) => {
    if (field) goField(field);
    setTab(t);
  }, []);

  useEffect(() => {
    setViewSink(setView);
    return () => setViewSink(null);
  }, []);

  const applyUpdate = useCallback((u: AnswerUpdate) => {
    setView((v) =>
      v && v.answers
        ? { ...v, answers: { ...v.answers, [u.answer.code]: u.answer }, sections: u.sections, totals: u.totals, transfer: u.transfer }
        : v,
    );
    // стан «мої задачі», зауваження тощо залежать від ревізії — оновимо «хто я» у фоні
    void refreshMe().catch(() => undefined);
  }, [refreshMe]);

  const nodes = useMemo(() => {
    const m = new Map<string, FNode>();
    fw?.nodes.forEach((n) => m.set(n.code, n));
    return m;
  }, [fw]);

  const afterRole = useCallback(async () => {
    const [m, v] = await Promise.all([api.me(), api.project()]);
    setMe(m);
    setView(v);
    setPicking(false);
    const home = m.roles.find((r) => r.id === m.role)?.home as Tab | undefined;
    setTab(home ?? 'overview');
  }, []);

  if (fatal) return <div className="page"><Msg kind="err">{fatal}</Msg></div>;
  if (!fw || !view || !me) return <div className="page muted">{t('Завантаження…')}</div>;

  if (!me.chosen) return <RolePicker me={me} onDone={() => void afterRole()} />;

  const switchLang = (): void => {
    const next = getLang() === 'en' ? 'uk' : 'en';
    void api.setLang(next).then(() => window.location.reload()).catch(() => undefined);
  };
  const roleChip = (
    <>
      <button className="linkbtn" onClick={() => setPicking(true)} title={t('Змінити роль')}>
        {t(me.roles.find((r) => r.id === me.role)?.short ?? '')}{me.name ? ` · ${me.name}` : ''}  {t('— змінити роль')}
      </button>
      {' · '}
      <button className="linkbtn" onClick={switchLang} title={t('Мова інтерфейсу')} aria-label={t('Мова інтерфейсу')}>
        🌐 {getLang() === 'en' ? 'Українська' : 'English'}
      </button>
    </>
  );

  if (!view.hasProject || !view.project) {
    return (
      <MeCtx.Provider value={{ me, refresh: refreshMe }}>
        <div className="page">
          <div className="small muted" style={{ textAlign: 'right' }}>{roleChip}</div>
          {me.allow.includes('POST /api/project') ? (
            <Welcome onView={setView} />
          ) : (
            <Msg kind="info">{t('Проєкту ще немає. Відкрийте файл .akop, який вам надіслали.')}</Msg>
          )}
        </div>
        {picking && <RolePicker me={me} onDone={() => void afterRole()} onCancel={() => setPicking(false)} />}
      </MeCtx.Provider>
    );
  }

  const p = view.project;
  const item = NAV.find((i) => i.tab === tab);
  const visible = item && navAllowed(item, me.role, me.allow);
  const cur: Tab = visible ? tab : 'overview';
  const has = (r: string) => me.allow.includes(r);
  const ro: Partial<Record<Tab, boolean>> = {
    matrix: !has('POST /api/matrix/import'),
    calendar: !has('POST /api/deadlines'),
    sources: !has('POST /api/sources/file'),
    versions: !has('POST /api/snapshots'),
    remarks: !has('PUT /api/remarks/{id}'),
    evidence: !(has('POST /api/evidence/file') && me.editable),
    settings: !has('PUT /api/settings'),
  };
  const readOnly = !!ro[cur];
  const roWhy =
    cur === 'evidence' && has('POST /api/evidence/file') && !me.editable
      ? t('У цьому стані справи докази не змінюються (БП-06)')
      : t('Ваша роль лише переглядає цей розділ');

  const comments = p.case.comments ?? [];
  const open = comments.filter((c) => c.status === 'OPEN' && c.kind !== 'COMMENT');
  const crit = open.filter((c) => c.severity === 'CRITICAL').length;
  const badges: Parameters<typeof Sidebar>[0]['badges'] = {};
  if (badge && badge.blockers > 0) badges.readiness = { n: badge.blockers, cls: 'bad', title: t('Блокуючі проблеми готовності') };
  if (me.role === 'EXECUTOR' && me.myTasks > 0) badges.tasks = { n: me.myTasks, cls: 'warn', title: t('Призначені вам поля') };
  if (open.length > 0) badges.audit = { n: open.length, cls: crit > 0 ? 'bad' : 'warn', title: crit > 0 ? t('Відкритих зауважень: {1}, критичних: {2}', open.length, crit) : t('Відкритих зауважень: {1}', open.length) };
  if (me.canApprove) badges.approval = { n: '!', cls: 'bad', title: t('Очікує вашого рішення') };

  const aiTag = !ai ? null : !ai.status.running ? (
    <span className="tag bad" title={ai.status.error}>{ai.profile === 'cloud' ? t('OpenAI недоступний') : t('Сервер моделей не запущено')}</span>
  ) : ai.status.error ? (
    <span className="tag warn" title={ai.status.error}>{t('AI: перевірте ключ API')}</span>
  ) : !ai.model ? (
    <span className="tag warn">AI{ai.profile === 'cloud' ? ' ☁' : ''}{t(': оберіть модель')}</span>
  ) : ai.modelInstalled ? (
    <span className="tag ok" title={ai.profile === 'cloud' ? t('Тексти для перевірки передаються в OpenAI') : t('Модель працює на цьому комп’ютері')}>AI {ai.profile === 'cloud' ? '☁' : '⌂'}: {ai.model}</span>
  ) : (
    <span className="tag warn">{t('AI: моделі «')}{ai.model}{t('» немає на сервері')}</span>
  );

  const content = (() => {
    switch (cur) {
      case 'overview': return <Overview me={me} view={view} badge={badge} onGo={go} onView={setView} />;
      case 'tasks': return <TasksTab fw={fw} view={view} onUpdate={applyUpdate} onGo={go} />;
      case 'fill': return <Fill fw={fw} nodes={nodes} view={view} onUpdate={applyUpdate} onView={setView} />;
      case 'audit': return <AuditTab fw={fw} view={view} onUpdate={applyUpdate} onView={setView} onGo={go} />;
      case 'approval': return <ApprovalTab view={view} onView={setView} />;
      case 'readiness': return <ReadinessTab onGo={go} onLoaded={setBadge} />;
      case 'sources': return <SourcesTab />;
      case 'matrix': return <MatrixTab />;
      case 'calendar': return <CalendarTab onGo={(t) => go(t)} />;
      case 'versions': return <VersionsTab onView={setView} />;
      case 'remarks': return <RemarksTab fw={fw} view={view} onView={setView} />;
      case 'transfer': return <Transfer view={view} onUpdate={applyUpdate} onView={setView} onGo={go} />;
      case 'evidence': return <Evidence fw={fw} view={view} onView={setView} />;
      case 'project': return <ProjectTab view={view} onView={setView} />;
      case 'settings': return <SettingsTab ai={ai} onChanged={refreshAi} />;
      case 'security': return <SecurityTab />;
      case 'passport': return <PassportTab view={view} onView={setView} />;
      case 'library': return <LibraryTab fw={fw} view={view} onView={setView} />;
      case 'syllabus': return <SyllabusTab view={view} onView={setView} ai={ai} />;
    }
  })();

  return (
    <MeCtx.Provider value={{ me, refresh: refreshMe }}>
      <div className={`shell ${collapsed ? 'collapsed' : ''}`}>
        <Sidebar
          me={me}
          tab={cur}
          program={p.program.name}
          state={p.case.state}
          collapsed={collapsed}
          badges={badges}
          onTab={setTab}
          onToggle={() => {
            setCollapsed(!collapsed);
            try {
              window.localStorage.setItem(COLLAPSE_KEY, collapsed ? '0' : '1');
            } catch {
              /* сховище недоступне */
            }
          }}
          onRole={() => setPicking(true)}
        />
        <div className="content">
          <div className="top">
            <h1>{item?.title ?? t('Огляд справи')}</h1>
            {readOnly && <span className="tag warn" title={roWhy}>{t('Лише перегляд')}</span>}
            <div className="grow" />
            {view.totals && (
              <span className="small muted">
                
                {t('Готово')} {view.totals.ready}/{view.totals.total}  {t('· перенесено')} {view.transfer?.done}/{view.transfer?.total}
              </span>
            )}
            {aiTag}
            <Notifications role={me.role} revision={view.project?.revision ?? 0} onGo={go} />
            {build && <span className="small muted" title={t('Версія збірки застосунку')}>{t('збірка')} {build}</span>}
          </div>
          <fieldset className="ro" disabled={readOnly}>{content}</fieldset>
        </div>
      </div>
      {picking && <RolePicker me={me} onDone={() => void afterRole()} onCancel={() => setPicking(false)} />}
    </MeCtx.Provider>
  );
}
