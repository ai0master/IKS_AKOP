import { createContext, useContext } from 'react';
import type { Me } from './types';

const empty: Me = {
  role: '', name: '', chosen: false, label: '', roles: [], allow: [], editable: false, marksOpen: false,
  transitions: [], canApprove: false, myTasks: 0,
};

interface Ctx {
  me: Me;
  refresh: () => Promise<void>;
}

export const MeCtx = createContext<Ctx>({ me: empty, refresh: async () => undefined });

export const useMe = (): Me => useContext(MeCtx).me;
export const useRefreshMe = (): (() => Promise<void>) => useContext(MeCtx).refresh;

/** Чи дозволено поточній ролі маршрут API (за таблицею прав сервера). */
export const useCan = (): ((pattern: string) => boolean) => {
  const me = useMe();
  return (pattern) => me.allow.includes(pattern);
};

export const ROLE = {
  admin: 'ADMIN', quality: 'QUALITY', head: 'HEAD', guarantor: 'GUARANTOR', executor: 'EXECUTOR', auditor: 'AUDITOR', expert: 'EXPERT',
} as const;
