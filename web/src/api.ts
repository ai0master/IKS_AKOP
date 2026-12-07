import type {
  AiStatus, AnswerUpdate, CloudInput, Profile, DraftResult, ImportInfo, MatrixResult, Outline, ProbeResult, ProjectView, Resolution, Review, Settings, SettingsInput, TransferPackage, Framework, SourceDoc, SourceList, ExpertImport,
  ReadinessReport, SnapshotMeta, DiffResponse, CalendarResponse, MatrixView, MatrixCandidate,
  Me, Comment, CommentKind, Severity3, AuditEvent, Passport, LibDoc, Notice, Guide, SecondOpinion, ChatMsg, ChatFrom } from './types';
import { t, locale } from './i18n';

export class ApiError extends Error {
  status: number;
  data?: unknown; // розібране тіло відповіді (для 409: needText, evidence)
  constructor(message: string, status: number, data?: unknown) {
    super(message);
    this.status = status;
    this.data = data;
  }
}

async function call<T>(method: string, path: string, body?: unknown, raw?: BodyInit): Promise<T> {
  const headers: Record<string, string> = {};
  if (method !== 'GET') headers['X-Akop'] = '1';
  let payload: BodyInit | undefined = raw;
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json';
    payload = JSON.stringify(body);
  }
  let res: Response;
  try {
    res = await fetch(path, { method, headers, body: payload });
  } catch {
    throw new ApiError(t('Немає зв’язку з локальним сервером застосунку. Перевірте, що akop.exe запущено.'), 0);
  }
  const text = await res.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = null;
  }
  if (!res.ok) {
    const msg = (data as { error?: string } | null)?.error ?? t('Помилка {1}', res.status);
    throw new ApiError(msg, res.status, data);
  }
  return data as T;
}

export const api = {
  about: () => call<{ build: string; dataDir: string; lang: string }>('GET', '/api/about'),
  openDataDir: () => call<{ dir: string }>('POST', '/api/data/open'),
  framework: () => call<Framework>('GET', '/api/framework'),
  project: () => call<ProjectView>('GET', '/api/project'),
  createProject: (name: string, level: string, edboId: string) =>
    call<ProjectView>('POST', '/api/project', { name, level, edboId }),
  putAnswer: (code: string, text: string) => call<AnswerUpdate>('PUT', `/api/answers/${code}`, { text }),
  setReady: (code: string, ready: boolean) => call<AnswerUpdate>('POST', `/api/answers/${code}/ready`, { ready }),
  setMark: (code: string, on: boolean) => call<AnswerUpdate>('POST', `/api/answers/${code}/mark`, { on }),
  setState: (to: string, reason = '') => call<ProjectView>('POST', '/api/case/state', { to, reason }),
  publication: (url: string) => call<ProjectView>('POST', '/api/case/publication', { url }),
  decision: (text: string) => call<ProjectView>('POST', '/api/case/decision', { text }),
  decide: (approve: boolean, comment: string) => call<ProjectView>('POST', '/api/approval/decide', { approve, comment }),
  me: () => call<Me>('GET', '/api/me'),
  setLang: (lang: 'uk' | 'en') => call<{ lang: string }>('PUT', '/api/lang', { lang }),
  setMe: (role: string, name: string) => call<Me>('PUT', '/api/me', { role, name }),
  assign: (code: string, name: string) => call<AnswerUpdate>('PUT', `/api/answers/${code}/assignee`, { name }),
  verify: (code: string, on: boolean) => call<AnswerUpdate>('POST', `/api/answers/${code}/verify`, { on }),
  comments: (code?: string) => call<{ comments: Comment[] }>('GET', `/api/comments${code ? `?code=${encodeURIComponent(code)}` : ''}`),
  addComment: (o: { code: string; kind?: CommentKind; severity?: Severity3; text: string }) =>
    call<{ comment: Comment }>('POST', '/api/comments', o),
  setComment: (id: string, status: string, resolution = '') =>
    call<{ comments: Comment[] }>('PUT', `/api/comments/${id}`, { status, resolution }),
  securityLog: () => call<{ events: AuditEvent[] }>('GET', '/api/audit'),
  recordSubmission: (ref: string) => call<ProjectView>('POST', '/api/case/submission', { ref }),
  transfer: () => call<TransferPackage>('GET', '/api/transfer'),

  addEvidenceFile: (form: FormData) => call<ProjectView>('POST', '/api/evidence/file', undefined, form),
  addEvidenceUrl: (o: { title: string; url: string; code?: string }) =>
    call<ProjectView>('POST', '/api/evidence/url', {
      Title: o.title, URL: o.url, Code: o.code ?? '',
    }),
  linkEvidence: (id: string, code: string, on: boolean) =>
    call<ProjectView>('POST', `/api/evidence/${id}/link`, { code, on }),
  deleteEvidence: (id: string) => call<ProjectView>('DELETE', `/api/evidence/${id}`),

  importFile: (file: File) => call<ImportInfo>('POST', '/api/import', undefined, file),
  importApply: (token: string, resolutions: Record<string, Resolution>) =>
    call<ProjectView>('POST', '/api/import/apply', { token, resolutions }),
  importReplace: (token: string) => call<ProjectView>('POST', '/api/import/replace', { token }),

  settings: () => call<Settings>('GET', '/api/settings'),
  saveSettings: (s: SettingsInput) => call<Settings>('PUT', '/api/settings', s),
  saveCloud: (c: CloudInput) => call<Settings>('PUT', '/api/settings/cloud', c),
  setActive: (active: Profile) => call<Settings>('PUT', '/api/settings/active', { active }),
  aiStatus: (profile?: Profile) => call<AiStatus>('GET', '/api/ai/status' + (profile ? `?profile=${profile}` : '')),
  aiProbe: () => call<ProbeResult>('POST', '/api/ai/probe'),
  aiMatrix: () => call<{ model: string; results: MatrixResult[] }>('POST', '/api/ai/matrix'),
  aiReview: (code: string, text: string) => call<Review>('POST', '/api/ai/review', { code, text }),
  chat: (code: string) => call<{ messages: ChatMsg[] }>('GET', `/api/chat/${code}`),
  sendChat: (code: string, message: string, useText: boolean, from: ChatFrom) =>
    call<{ messages: ChatMsg[] }>('POST', '/api/ai/chat', { code, message, useText, from }),
  clearChat: (code: string) => call<{ messages: ChatMsg[] }>('DELETE', `/api/chat/${code}`),
  aiReview2: (code: string, text: string) => call<SecondOpinion>('POST', '/api/ai/review2', { code, text }),
  setHybrid: (routing: Record<string, Profile>, fallback: boolean) => call<Settings>('PUT', '/api/settings/hybrid', { routing, fallback }),
  guide: (code: string) => call<Guide>('GET', `/api/guide/${encodeURIComponent(code)}`),
  prompt: (code: string, kind: 'review' | 'outline' | 'compose') => call<{ system: string; user: string; text: string }>('GET', `/api/prompt/${encodeURIComponent(code)}?kind=${kind}`),
  aiOutline: (code: string) => call<Outline>('POST', '/api/ai/outline', { code }),
  aiFactCheck: (id: string) => call<ProjectView>('POST', '/api/ai/factcheck', { id }),
  addFact: (o: { code: string; evidence: string; claim: string; locator: string }) => call<ProjectView>('POST', '/api/facts', o),
  updateFact: (id: string, o: { claim?: string; locator?: string; verified?: boolean }) => call<ProjectView>('PUT', `/api/facts/${id}`, o),
  deleteFact: (id: string) => call<ProjectView>('DELETE', `/api/facts/${id}`),
  putEvidenceText: (id: string, text: string) => call<{ ok: boolean }>('PUT', `/api/evidence/${id}/text`, { text }),
  aiDraft: (code: string, from: 'sources' | 'evidence' = 'sources') => call<DraftResult>('POST', '/api/ai/draft', { code, from }),

  importExpert: (name: string, text: string) => call<ExpertImport>('POST', '/api/expert/import', { name, text }),
  addRemark: (o: { criterion: number; sub: string; text: string }) => call<ProjectView>('POST', '/api/remarks', o),
  updateRemark: (id: string, o: { status?: string; owner?: string; due?: string; action?: string; text?: string; factIds?: string[] }) =>
    call<ProjectView>('PUT', `/api/remarks/${id}`, o),
  deleteRemark: (id: string) => call<ProjectView>('DELETE', `/api/remarks/${id}`),

  sources: () => call<SourceList>('GET', '/api/sources'),
  addSourceFile: (form: FormData) => call<{ doc: SourceDoc; added: boolean }>('POST', '/api/sources/file', undefined, form),
  addSourceText: (name: string, kind: 'pdf' | 'txt', text: string) =>
    call<{ doc: SourceDoc; added: boolean }>('POST', '/api/sources/text', { name, kind, text }),
  deleteSource: (id: string) => call<SourceList>('DELETE', `/api/sources/${id}`),

  readiness: () => call<ReadinessReport>('GET', '/api/readiness'),

  snapshots: () => call<{ snapshots: SnapshotMeta[] }>('GET', '/api/snapshots'),
  createSnapshot: (name: string) => call<{ snapshot: SnapshotMeta; snapshots: SnapshotMeta[] }>('POST', '/api/snapshots', { name }),
  deleteSnapshot: (id: string) => call<{ snapshots: SnapshotMeta[] }>('DELETE', `/api/snapshots/${id}`),
  diffSnapshot: (id: string, against?: string) =>
    call<DiffResponse>('GET', `/api/snapshots/${id}/diff${against ? `?against=${encodeURIComponent(against)}` : ''}`),
  restoreField: (id: string, code: string) => call<ProjectView>('POST', `/api/snapshots/${id}/restore`, { code }),

  calendar: () => call<CalendarResponse>('GET', '/api/calendar'),
  addDeadline: (o: { title: string; date: string; note: string }) => call<CalendarResponse>('POST', '/api/deadlines', o),
  updateDeadline: (id: string, o: { title?: string; date?: string; note?: string; done?: boolean }) =>
    call<CalendarResponse>('PUT', `/api/deadlines/${id}`, o),
  deleteDeadline: (id: string) => call<CalendarResponse>('DELETE', `/api/deadlines/${id}`),

  matrix: () => call<MatrixView>('GET', '/api/matrix'),
  matrixParse: (name: string, body: Blob | string) =>
    call<{ candidates: MatrixCandidate[]; tables: number }>('POST', `/api/matrix/parse?name=${encodeURIComponent(name)}`, undefined, body),
  matrixImport: (name: string, body: Blob | string, pick?: number) =>
    call<{ view: MatrixView; warnings: string[] }>(
      'POST',
      `/api/matrix/import?name=${encodeURIComponent(name)}${pick === undefined ? '' : `&pick=${pick}`}`,
      undefined,
      body,
    ),
  matrixScan: () => call<{ view: MatrixView; scanned: number; unmatched: string[]; multi: string[] }>('POST', '/api/matrix/scan'),
  matrixUpdate: (code: string, o: { elective?: boolean; credits?: number; docId?: string; declared?: string }) =>
    call<MatrixView>('PUT', `/api/matrix/components/${encodeURIComponent(code)}`, o),
  matrixDelete: () => call<MatrixView>('DELETE', '/api/matrix'),

  // v15
  putPassport: (passport: Passport, dates?: Record<string, string>) => call<ProjectView>('PUT', '/api/passport', { passport, dates }),
  setAuditor: (name: string, on: boolean) => call<ProjectView>('POST', '/api/auditors', { name, on }),
  putScore: (section: string, o: { level: string; risk: string; note: string }) => call<ProjectView>('PUT', `/api/scores/${section}`, o),
  addRequest: (o: RequestBody) => call<ProjectView>('POST', '/api/requests', o),
  updateRequest: (id: string, o: RequestBody) => call<ProjectView>('PUT', `/api/requests/${id}`, o),
  deleteRequest: (id: string) => call<ProjectView>('DELETE', `/api/requests/${id}`),
  submitAnswer: (code: string, on: boolean) => call<AnswerUpdate>('POST', `/api/answers/${code}/submit`, { on }),
  history: (code: string) => call<{ code: string; versions: HistoryVersion[] }>('GET', `/api/answers/${code}/history`),
  diffVersions: (code: string, from: string, to: string) =>
    call<{ segments: { op: string; text: string }[]; added: number; removed: number }>(
      'GET', `/api/answers/${code}/diff?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`),
  restoreVersion: (code: string, at: string) => call<AnswerUpdate>('POST', `/api/answers/${code}/restore`, { at }),

  library: () => call<{ docs: LibDoc[]; today: string }>('GET', '/api/library'),
  addLibraryFile: (form: FormData) => call<{ doc: LibDoc }>('POST', '/api/library/file', undefined, form),
  addLibraryUrl: (o: { title: string; url: string; category: string; validUntil: string }) =>
    call<{ doc: LibDoc }>('POST', '/api/library/url', { Title: o.title, URL: o.url, Category: o.category, ValidUntil: o.validUntil }),
  updateLibrary: (id: string, o: { title: string; category: string; note: string; approvedAt: string; validUntil: string; url?: string }) =>
    call<{ doc: LibDoc }>('PUT', `/api/library/${id}`, { Title: o.title, Category: o.category, Note: o.note, ApprovedAt: o.approvedAt, ValidUntil: o.validUntil, URL: o.url ?? '' }),
  libraryVersion: (id: string, form: FormData) => call<{ doc: LibDoc }>('POST', `/api/library/${id}/version`, undefined, form),
  deleteLibrary: (id: string) => call<{ docs: LibDoc[]; today: string }>('DELETE', `/api/library/${id}`),
  attachLibrary: (id: string, code: string) => call<ProjectView>('POST', `/api/library/${id}/attach`, { code }),
  evidenceVersion: (id: string, form: FormData) => call<ProjectView>('POST', `/api/evidence/${id}/version`, undefined, form),
  syncEvidence: (id: string) => call<ProjectView>('POST', `/api/evidence/${id}/sync`),
  checkLinks: () => call<{ items: { id: string; source: string; title: string; url: string; code: number; error?: string; ok: boolean }[]; checked: number; broken: number }>('POST', '/api/links/check', {}),

  notifications: () => call<{ items: Notice[]; unread: number }>('GET', '/api/notifications'),
  readNotifications: (o: { ids?: string[]; all?: boolean }) => call<{ items: Notice[]; unread: number }>('POST', '/api/notifications/read', o),

  analyzeSyllabus: (o: { key?: string; all?: boolean; ai?: boolean }) => call<ProjectView>('POST', '/api/syllabus/analyze', o),
  syllabusComments: (key: string, indexes: number[]) => call<{ created: number; view: ProjectView }>('POST', '/api/syllabus/comments', { key, indexes }),
  deleteSyllabus: (key: string) => call<ProjectView>('DELETE', `/api/syllabus/${encodeURIComponent(key)}`),
};

export interface RequestBody {
  date: string; code: string; responsible: string; due: string; text: string; response: string; status: string;
}
export interface HistoryVersion { at: string; by?: string; chars: number; text: string; current: boolean }

export const fmtDate = (iso?: string): string => {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' });
};
