import { NAV, navAllowed } from './nav';
import type { Tab } from './nav';
import type { Me } from './types';
import { STATE_LABELS } from './ui';
import { t, getLang } from './i18n';
import { api } from './api';

interface Props {
  me: Me;
  tab: Tab;
  program: string;
  state: string;
  collapsed: boolean;
  badges: Partial<Record<Tab, { n: number | string; cls: string; title?: string }>>;
  onTab: (t: Tab) => void;
  onToggle: () => void;
  onRole: () => void;
}

/** Бічна навігація: групи розділів, лише доступні ролі; значки показують, де потрібна увага. */
export function Sidebar({ me, tab, program, state, collapsed, badges, onTab, onToggle, onRole }: Props) {
  const items = NAV.filter((i) => navAllowed(i, me.role, me.allow));
  const groups: string[] = [];
  items.forEach((i) => groups.includes(i.group) || groups.push(i.group));
  const role = me.roles.find((r) => r.id === me.role);
  return (
    <nav className={`nav ${collapsed ? 'collapsed' : ''}`} aria-label={t('Навігація')}>
      <div className="nav-head">
        <button className="nav-toggle" onClick={onToggle} title={collapsed ? t('Розгорнути меню') : t('Згорнути меню')} aria-label={t('Згорнути або розгорнути меню')}>☰</button>
        {!collapsed && (
          <div className="nav-brand">
            <b>{t('ІКС АКОП')}</b>
            <div className="small muted nav-prog" title={program}>{program}</div>
          </div>
        )}
      </div>
      {!collapsed && <div className="nav-state"><span className="tag">{STATE_LABELS[state] ?? state}</span></div>}
      <div className="nav-scroll">
        {groups.map((g) => (
          <div key={g} className="nav-group">
            {!collapsed && <div className="nav-title">{g}</div>}
            {collapsed && <div className="nav-sep" />}
            {items.filter((i) => i.group === g).map((i) => {
              const b = badges[i.tab];
              return (
                <button key={i.tab} className={`nav-item ${tab === i.tab ? 'on' : ''}`} onClick={() => onTab(i.tab)} title={collapsed ? `${i.title} — ${i.hint}` : i.hint} aria-current={tab === i.tab ? 'page' : undefined}>
                  <span className="ico">{i.icon}</span>
                  {!collapsed && <span className="grow nav-label">{i.title}</span>}
                  {b && <span className={`tag ${b.cls} nav-badge`} title={b.title}>{b.n}</span>}
                </button>
              );
            })}
          </div>
        ))}
      </div>
      <button className="nav-role" onClick={onRole} title={t('Змінити роль')}>
        <span className="ico">👤</span>
        {!collapsed && (
          <span className="nav-who">
            <b>{t(role?.short ?? me.role)}</b>
            <span className="small muted">{me.name || t('без імені')}  {t('· змінити')}</span>
          </span>
        )}
      </button>
      <button
        className="nav-role"
        onClick={() => { void api.setLang(getLang() === 'en' ? 'uk' : 'en').then(() => window.location.reload()).catch(() => undefined); }}
        title={t('Мова інтерфейсу')}
        aria-label={t('Мова інтерфейсу')}
      >
        <span className="ico">🌐</span>
        {!collapsed && <span className="nav-who"><b>{getLang() === 'en' ? 'English' : 'Українська'}</b><span className="small muted">{getLang() === 'en' ? 'Українська' : 'English'} ↔</span></span>}
      </button>
    </nav>
  );
}
