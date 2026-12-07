export type Kind = 'SECTION' | 'GROUP' | 'FIELD';

export interface FNode {
  code: string;
  parent: string;
  title: string;
  kind: Kind;
  fieldType: string;
  maxChars: number;
  phdOnly: boolean;
  note: string;
}

export interface Framework {
  version: string;
  nodes: FNode[];
}

export interface Status {
  length: number;
  limit: number;
  empty: boolean;
  over: boolean;
  ready: boolean;
  transferred: boolean;
}

export type FieldState = 'NOT_STARTED' | 'IN_PROGRESS' | 'SUBMITTED_TO_GUARANTOR' | 'IN_AUDIT' | 'NEEDS_CORRECTION' | 'VERIFIED';

export interface AnswerView {
  state?: FieldState;
  submittedAt?: string;
  submittedBy?: string;
  versions?: number;
  code: string;
  text: string;
  version: number;
  updatedAt: string;
  status: Status;
  assignee?: string;
  verified?: boolean;
  open?: number;
  canEdit: boolean;
  hidden?: boolean;
}

export interface Stats {
  section: string;
  total: number;
  filled: number;
  ready: number;
  over: number;
  transferred: number;
}

export interface Evidence {
  id: string;
  kind: 'FILE' | 'URL';
  file?: string;
  url?: string;
  title: string;
  approvedAt?: string;
  validUntil?: string;
  version?: number;
  versions?: { n: number; file: string; sha256: string; at: string; by?: string }[] | null;
  libraryId?: string;
  libVersion?: number;
  purpose?: '' | 'SUBMISSION_PROOF' | 'EG_RESPONSE';
  request?: string;
  checkCode?: number;
  checkAt?: string;
  checkError?: string;
}

export interface Passport {
  accrType: string;
  year: string;
  specialty: string;
  field: string;
  form: string;
  language: string;
  department: string;
  faculty: string;
  guarantor: string;
  contact: string;
  status: string;
  updatedAt?: string;
}

export interface AuditorRef { name: string; at: string; by?: string; removed?: boolean }
export interface Score { section: string; level?: string; risk?: string; by?: string; at: string; note?: string }
export interface ExpertRequest {
  id: string; date: string; code?: string; responsible?: string; due?: string;
  status: 'OPEN' | 'ANSWERED' | 'CLOSED'; createdBy?: string; createdAt: string; updatedAt: string;
  deleted?: boolean; text: string; response?: string;
}
export interface SyllabusFinding {
  criterion: number; severity: Severity3; kind: string; source: 'RULE' | 'AI' | 'DUP';
  verified?: boolean; comment?: string; text: string; quote?: string;
}
export interface Syllabus {
  key: string; docId?: string; docName?: string; name: string; hash?: string; analyzedAt: string; model?: string;
  ects?: number; outcomes: string[] | null; literature?: number; litRecent?: number; summary?: string;
  findings: SyllabusFinding[] | null;
}

export interface LibDoc {
  id: string; title: string; kind: 'FILE' | 'URL'; file?: string; url?: string; sha256?: string;
  category?: string; note?: string; approvedAt?: string; validUntil?: string; version: number;
  versions?: { n: number; file: string; at: string; by?: string }[] | null;
  addedBy?: string; addedAt: string; updatedAt: string; checkCode?: number; checkAt?: string; checkError?: string;
}

export interface Notice {
  id: string; kind: string; severity: 'info' | 'warn' | 'urgent'; title: string; detail?: string; tab?: string; ref?: string; read: boolean;
}

export interface Link {
  answer: string;
  evidence: string;
}

export type Verdict = 'SUPPORTS' | 'PARTIAL' | 'NOT_FOUND' | 'CONTRADICTS';

/** Картка факту: твердження з тексту поля, яке підтверджує конкретний доказ. */
export interface Fact {
  id: string;
  answer: string;
  evidence: string;
  claim: string;
  locator?: string;
  verified?: boolean;
  verdict?: Verdict;
  quote?: string;
  note?: string;
  checkedAt?: string;
  checkedBy?: string;
}

export type RemarkStatus = 'open' | 'progress' | 'done' | 'dismissed';

/** Зауваження експертів (ЕГ, ГЕР) або власне; хід усунення. */
export interface Remark {
  id: string;
  source: 'eg' | 'ger' | 'own';
  criterion: number;
  sub?: string;
  kind: 'weakness' | 'defect' | 'recommendation' | 'own';
  page?: number;
  status: RemarkStatus;
  owner?: string;
  due?: string;
  updatedAt?: string;
  text: string;
  action?: string;
  factIds: string[] | null;
}

export interface CritLevel {
  n: number;
  eg?: string;
  ger?: string;
  strengths?: string;
  reason?: string;
}

export interface ExpertInfo {
  programId?: string;
  programName?: string;
  egFile?: string;
  egVisit?: string;
  egDecision?: string;
  gerFile?: string;
  gerDate?: string;
  gerCase?: string;
  gerVotes?: string;
  gerDecision?: string;
  levels: CritLevel[] | null;
}

export interface ExpertImport {
  summary: { kind: 'eg' | 'ger'; added: number; existing: number; found: number; warning: string };
  view: ProjectView;
}

export interface LogEntry {
  id: string;
  at: string;
  by?: string;
  msg: string;
}

export type Severity3 = 'INFO' | 'MINOR' | 'CRITICAL';
export type CommentKind = 'MISSING_EVIDENCE' | 'OUTDATED' | 'INCOMPLETE' | 'TECHNICAL' | 'COMMENT';

/** Зауваження (аудит) або коментар до поля. */
export interface Comment {
  id: string;
  code: string;
  kind: CommentKind;
  severity: Severity3;
  status: 'OPEN' | 'RESOLVED' | 'WONT_FIX';
  author: string;
  role: string;
  createdAt: string;
  updatedAt: string;
  closedBy?: string;
  text: string;
  resolution?: string;
}

export interface ApprovalStep {
  n: number;
  title: string;
  role: string;
  status: 'PENDING' | 'APPROVED' | 'REJECTED';
  by?: string;
  at?: string;
  comment?: string;
}

export interface RoleInfo {
  id: string;
  short: string;
  title: string;
  about: string;
  home: string;
}

export interface TransitionOpt {
  to: string;
  allowed: boolean;
  blockers: string[];
  auto?: 'submission' | 'approval' | 'decision';
  who: string[];
}

/** Поточний користувач: роль, ім'я, дозволені маршрути й можливості в поточному стані справи. */
export interface Me {
  role: string;
  name: string;
  chosen: boolean;
  label: string;
  roles: RoleInfo[];
  allow: string[];
  state?: string;
  editable: boolean;
  marksOpen: boolean;
  transitions: TransitionOpt[];
  canApprove: boolean;
  currentStep?: ApprovalStep;
  myTasks: number;
}

export interface AuditEvent {
  at: string;
  role: string;
  name?: string;
  kind: string;
  action: string;
  note?: string;
}

export interface Submission {
  recorded: boolean;
  at?: string;
  ref?: string;
}

export interface Project {
  projectId: string;
  revision: number;
  savedAt: string;
  savedBy: string;
  program: { edboId: string; name: string; level: string };
  case: {
    state: string;
    stateAt: string;
    evidence: Evidence[] | null;
    links: Link[] | null;
    facts: Fact[] | null;
    expert: ExpertInfo;
    remarks: Remark[] | null;
    submission: Submission;
    publication: { recorded: boolean; at?: string; url?: string };
    decision: { recorded: boolean; at?: string; text?: string };
    comments: Comment[] | null;
    approval: { round: number; steps: ApprovalStep[] | null };
    log: LogEntry[] | null;
    passport?: Passport;
    auditors?: AuditorRef[] | null;
    scores?: Score[] | null;
    requests?: ExpertRequest[] | null;
    syllabi?: Syllabus[] | null;
  };
}

export interface ProjectView {
  hasProject: boolean;
  project?: Project;
  answers?: Record<string, AnswerView>;
  sections?: Stats[];
  totals?: Stats;
  transfer?: { done: number; total: number };
  keyDates?: Record<string, string>;
}

export interface AnswerUpdate {
  answer: AnswerView;
  sections: Stats[];
  totals: Stats;
  transfer: { done: number; total: number };
}

export interface TransferRow {
  type: 'section' | 'group' | 'field';
  code: string;
  title: string;
  fieldType?: string;
  limit?: number;
  length?: number;
  text?: string;
  empty?: boolean;
  over?: boolean;
  ready?: boolean;
  transferred?: boolean;
  count?: string;
}

export interface TransferPackage {
  rows: TransferRow[];
  done: number;
  total: number;
  complete: boolean;
  submission: Submission;
  state: string;
}

export interface Conflict {
  code: string;
  title: string;
  localText: string;
  incomingText: string;
  localUpdated: string;
  incomingUpdated: string;
}

export interface Plan {
  actions: Record<string, string>;
  takeIncoming: string[] | null;
  keepLocal: string[] | null;
  conflicts: Conflict[] | null;
  newEvidence: number;
  incomingRevision: number;
  incomingSavedAt: string;
  incomingSavedBy: string;
}

export interface ImportInfo {
  token: string;
  sameProject: boolean;
  hasLocal: boolean;
  plan?: Plan;
  programName: string;
  revision: number;
  savedAt: string;
  savedBy: string;
}

export interface Resolution {
  choice: 'local' | 'incoming' | 'custom';
  text: string;
}

export type Profile = 'local' | 'cloud';

export interface Settings {
  provider: 'openai' | 'ollama';
  baseUrl: string;
  model: string;
  apiKeySet: boolean;
  active: Profile;
  cloudUrl: string;
  cloudModel: string;
  cloudKeySet: boolean;
  cloudConsent: boolean;
  cloudConfigured: boolean;
  routing: Record<string, Profile>; // завдання → профіль (порожньо: за активним)
  fallback: boolean;
  tasks: string[];
}

/** Звідки прийшла відповідь моделі. */
export interface Via {
  profile: Profile;
  model: string;
  fallback: boolean;
}

export interface SecondSide {
  profile: Profile;
  model: string;
  review?: Review;
  error?: string;
}

export interface SecondOpinion {
  local: SecondSide;
  cloud: SecondSide;
  compare: { verdictsDiffer: boolean; commonRisks: string[]; onlyLocal: string[]; onlyCloud: string[] };
}

export interface CloudInput {
  baseUrl: string;
  model: string;
  apiKey?: string;
  clearApiKey?: boolean;
  consent: boolean;
}

export interface SettingsInput {
  provider: 'openai' | 'ollama';
  baseUrl: string;
  model: string;
  apiKey?: string;
  clearApiKey?: boolean;
}

export interface AiStatus {
  status: { provider: string; running: boolean; version?: string; models: string[] | null; error?: string };
  provider: 'openai' | 'ollama' | 'cloud';
  model: string;
  modelInstalled: boolean;
  profile: Profile;
  active: Profile;
  cloudConfigured: boolean;
}

export interface Issue {
  severity: 'CRITICAL' | 'MINOR' | 'INFO';
  message: string;
}

export interface Review {
  verdict: 'OK' | 'NEEDS_WORK';
  issues: Issue[] | null;
  missing: string[] | null;
  suggestions: string[] | null;
  risks?: Risk[] | null;
  via?: Via;
}

/** Ймовірна ознака суттєвого недоліку з Переліку НАЗЯВО. */
export interface Risk {
  code: string;
  text: string;
  reason: string;
}

/** Орієнтири НАЗЯВО для поля форми (пакет guide на сервері). */
export interface GuideSub {
  id: string;
  title: string;
  requirement: string;
  checks: string[] | null;
  evidence: string[] | null;
  drawbacks: { code: string; text: string }[] | null;
  notes: string[] | null;
  write: string[] | null;
}
export interface Guide {
  field: string;
  common?: string;
  subs: GuideSub[] | null;
  sources?: { title: string; url: string }[];
}

export interface Outline {
  points: string[] | null;
  via?: Via;
}

export interface Probe {
  ok: boolean;
  millis: number;
  text?: string;
  error?: string;
}

export interface ProbeResult {
  model: string;
  plain: Probe;
  repeat: Probe;
  structured: Probe;
  mode?: string;
}

export interface MatrixResult {
  name: string;
  ok: boolean;
  millis: number;
  error?: string;
}

export interface SourceDoc {
  id: string;
  name: string;
  kind: 'docx' | 'pdf' | 'txt';
  chars: number;
  addedAt: string;
}

export interface SourceList {
  docs: SourceDoc[];
  totalChars: number;
  maxDocs: number;
}

export interface DraftSource {
  n: number;
  doc: string;
  heading: string;
  page?: number;
  snippet: string;
}

export interface DraftResult {
  found: boolean;
  noMatch: boolean;
  text: string;
  missing: string[];
  clipped?: boolean;
  sources: DraftSource[];
  via?: Via;
  from?: 'sources' | 'evidence';
}

// ---------- v12: готовність, версії, календар, матриця ----------

export type Severity = 'blocker' | 'warning' | 'info';

export interface ReadinessIssue {
  severity: Severity;
  code: string;
  field?: string;
  title?: string;
  ref?: string;
  tab: 'fill' | 'evidence' | 'remarks' | 'transfer' | 'matrix';
  message: string;
}

export interface ReadinessReport {
  issues: ReadinessIssue[];
  blockers: number;
  warnings: number;
  infos: number;
  fields: number;
  filled: number;
  ready: number;
  percent: number;
  canSubmit: boolean;
  state: string;
  hint: string;
}

export interface SnapshotMeta {
  id: string;
  name: string;
  kind: 'manual' | 'auto' | 'import' | 'state';
  at: string;
  revision: number;
  state: string;
  filled: number;
  ready: number;
}

export interface DiffSeg {
  op: '=' | '+' | '-';
  text: string;
}

export interface FieldChange {
  code: string;
  title: string;
  kind: 'added' | 'removed' | 'changed' | 'ready';
  oldLen: number;
  newLen: number;
  added: number;
  removed: number;
  oldReady: boolean;
  newReady: boolean;
  segs?: DiffSeg[];
  oldText: string;
}

export interface NameChange {
  id: string;
  label: string;
}

export interface RemarkChange {
  id: string;
  label: string;
  from: string;
  to: string;
}

export interface DiffSummary {
  fields: FieldChange[];
  evidenceAdded: NameChange[];
  evidenceRemoved: NameChange[];
  factsAdded: NameChange[];
  factsRemoved: NameChange[];
  factsChanged: NameChange[];
  remarks: RemarkChange[];
  stateFrom?: string;
  stateTo?: string;
  total: number;
}

export interface DiffResponse {
  from: SnapshotMeta;
  to: SnapshotMeta | null;
  diff: DiffSummary;
}

export interface CalEvent {
  uid: string;
  kind: 'remark' | 'evidence' | 'deadline';
  date: string;
  title: string;
  detail?: string;
  ref: string;
  tab: string;
  days: number;
  late: boolean;
}

export interface Deadline {
  id: string;
  date: string;
  title: string;
  note?: string;
  done?: boolean;
}

export interface CalendarResponse {
  today: string;
  events: CalEvent[];
  done: Deadline[] | null;
}

export interface Component {
  code: string;
  name: string;
  credits?: number;
  elective?: boolean;
  planned: string[] | null;
  scanned?: boolean;
  declared: string[] | null;
  docId?: string;
  docName?: string;
  ruLit?: number;
  ruSample?: string;
}

export interface MatrixData {
  updatedAt?: string;
  source?: string;
  outcomes: string[] | null;
  components: Component[] | null;
}

export interface MatrixFinding {
  severity: Severity;
  code: string;
  component?: string;
  outcome?: string;
  message: string;
}

export interface MatrixView {
  matrix: MatrixData;
  report: {
    findings: MatrixFinding[];
    coverage: { outcome: string; count: number; by: string[] }[];
    components: number;
    outcomes: number;
    scanned: number;
    totalCredits: number;
    electiveCredits: number;
  };
  docs: { id: string; name: string }[];
}

export interface MatrixCandidate {
  index: number;
  transposed: boolean;
  outcomes: number;
  components: number;
  links: number;
  sample: string[];
  warnings: string[];
}

/** Повідомлення чату з моделлю по полю. */
export interface ChatMsg {
  role: 'user' | 'assistant';
  content: string;
  at: string;
  via?: Via;
  sources?: DraftSource[];
}

export type ChatFrom = 'all' | 'evidence' | 'sources' | 'none';
