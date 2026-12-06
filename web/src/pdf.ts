// Витяг тексту з PDF у браузері (pdf.js). Файл нікуди не надсилається: на сервер іде лише текст.
import { t } from './i18n';
// Бібліотека підвантажується тільки тоді, коли користувач справді завантажує PDF.

const MAX_PAGES = 600;

export async function extractPdfText(file: File, onProgress?: (page: number, total: number) => void): Promise<string> {
  const pdfjs = await import('pdfjs-dist');
  const Worker = (await import('pdfjs-dist/build/pdf.worker.min.mjs?worker')).default;
  if (!pdfjs.GlobalWorkerOptions.workerPort) pdfjs.GlobalWorkerOptions.workerPort = new Worker();

  const data = new Uint8Array(await file.arrayBuffer());
  const doc = await pdfjs.getDocument({ data, isEvalSupported: false, useSystemFonts: false }).promise;
  const total = Math.min(doc.numPages, MAX_PAGES);
  const pages: string[] = [];
  for (let i = 1; i <= total; i++) {
    const page = await doc.getPage(i);
    const content = await page.getTextContent();
    const items: PItem[] = [];
    for (const it of content.items) {
      if (!('str' in it) || it.str === '') continue;
      items.push({ str: it.str, x: it.transform[4] as number, y: it.transform[5] as number, w: it.width, h: it.height || Math.abs(it.transform[3] as number) || 10 });
    }
    const lines = assembleLines(items);
    const body = joinLines(lines);
    if (body.trim()) pages.push(t('[с. {1}]\n{2}', i, body)); // номер сторінки потрібен для посилань на місце в документі
    page.cleanup();
    onProgress?.(i, total);
  }
  await doc.destroy();
  return pages.filter(Boolean).join('\n');
}

export interface PItem {
  str: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

/**
 * Збирає рядки за координатами, а не за порядком у потоці PDF: деякі генератори виводять розділові знаки
 * й дефіси окремими шматками поза візуальним порядком, тоді текст «розсипається».
 */
export function assembleLines(raw: PItem[]): string[] {
  const items = mergeOverlaidPunct(raw);
  const sorted = [...items].sort((a, b) => b.y - a.y || a.x - b.x);
  const rows: PItem[][] = [];
  let rowY = 0;
  for (const it of sorted) {
    const row = rows[rows.length - 1];
    if (row && Math.abs(it.y - rowY) <= Math.max(2, it.h * 0.5)) {
      row.push(it);
    } else {
      rows.push([it]);
      rowY = it.y;
    }
  }
  const lines: string[] = [];
  for (const row of rows) {
    row.sort((a, b) => a.x - b.x);
    let line = '';
    let prevEnd = 0;
    row.forEach((it, i) => {
      if (i > 0 && it.x - prevEnd > it.h * 0.15 && !line.endsWith(' ') && !it.str.startsWith(' ')) line += ' ';
      line += it.str;
      prevEnd = it.x + it.w;
    });
    line = line.replace(/\s+/g, ' ').trim();
    if (line) lines.push(line);
  }
  return lines;
}

/**
 * Деякі генератори (зокрема LibreOffice) малюють дефіс чи крапку окремим шматком поверх довшого рядка,
 * а в самому рядку на їхньому місці лишається пробіл. Вставляємо такий знак у рядок на його місце.
 */
export function mergeOverlaidPunct(items: PItem[]): PItem[] {
  const out = items.map((i) => ({ ...i }));
  const gone = new Set<number>();
  out.forEach((p, pi) => {
    if (!/^[-–—.,;:!?]$/.test(p.str)) return;
    const ci = out.findIndex((c, k) => k !== pi && !gone.has(k) && c.str.length > 3 && Math.abs(c.y - p.y) <= 2 && p.x > c.x + 0.5 && p.x < c.x + c.w - 0.5);
    if (ci < 0) return;
    const c = out[ci];
    const chars = [...c.str];
    const guess = Math.round(((p.x - c.x) / c.w) * chars.length);
    let at = -1;
    for (let d = 0; d <= 3 && at < 0; d++) {
      for (const k of [guess - d, guess + d]) if (chars[k] === ' ') { at = k; break; }
    }
    const dash = /^[-–—]$/.test(p.str);
    if (at >= 0) chars.splice(at, 1, dash ? p.str : p.str + ' ');
    else chars.splice(Math.min(Math.max(guess, 0), chars.length), 0, p.str);
    c.str = chars.join('');
    gone.add(pi);
  });
  return out.filter((_, i) => !gone.has(i));
}

/** Склеює рядки одного абзацу: наступний рядок з малої літери продовжує попередній. */
export function joinLines(lines: string[]): string {
  const out: string[] = [];
  for (const l of lines) {
    const prev = out[out.length - 1];
    if (prev !== undefined && !/[.:;!?»”)]$/.test(prev) && /^[а-яіїєґa-z]/.test(l)) {
      out[out.length - 1] = prev + ' ' + l;
    } else {
      out.push(l);
    }
  }
  return out.join('\n');
}
