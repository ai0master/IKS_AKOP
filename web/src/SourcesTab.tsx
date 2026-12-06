import { useCallback, useEffect, useRef, useState } from 'react';
import { api, fmtDate } from './api';
import type { SourceList } from './types';
import { Msg, errText } from './ui';
import { extractPdfText } from './pdf';
import { t, locale } from './i18n';

const KIND: Record<string, string> = { docx: 'Word', pdf: 'PDF', txt: t('Текст') };

interface Item {
  name: string;
  state: 'work' | 'ok' | 'dup' | 'err';
  text: string;
}

export function SourcesTab({ onChanged }: { onChanged?: (n: number) => void }) {
  const [list, setList] = useState<SourceList | null>(null);
  const [err, setErr] = useState('');
  const [items, setItems] = useState<Item[]>([]);
  const [drag, setDrag] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  const apply = useCallback(
    (l: SourceList) => {
      setList({ ...l, docs: l.docs ?? [] });
      onChanged?.(l.docs.length);
    },
    [onChanged],
  );
  const reload = useCallback(() => api.sources().then(apply).catch((e) => setErr(errText(e))), [apply]);
  useEffect(() => void reload(), [reload]);

  const upload = async (files: File[]) => {
    setErr('');
    setItems(files.map((f) => ({ name: f.name, state: 'work', text: t('обробка…') })));
    const set = (i: number, it: Partial<Item>) => setItems((cur) => cur.map((x, k) => (k === i ? { ...x, ...it } : x)));
    for (let i = 0; i < files.length; i++) {
      const f = files[i];
      try {
        const lower = f.name.toLowerCase();
        let res;
        if (lower.endsWith('.pdf')) {
          const text = await extractPdfText(f, (p, total) => set(i, { text: t('читаю сторінку {1} з {2}…', p, total) }));
          res = await api.addSourceText(f.name, 'pdf', text);
        } else {
          const fd = new FormData();
          fd.append('file', f, f.name);
          res = await api.addSourceFile(fd);
        }
        set(i, res.added ? { state: 'ok', text: t('додано') } : { state: 'dup', text: t('такий самий файл уже є') });
      } catch (e) {
        set(i, { state: 'err', text: errText(e) });
      }
    }
    await reload();
  };

  const pick = (fl: FileList | null) => {
    if (fl && fl.length) void upload([...fl]);
    if (input.current) input.current.value = '';
  };

  const remove = async (id: string, name: string) => {
    if (!window.confirm(t('Видалити «{1}» зі списку джерел? Файл на диску не зачіпається.', name))) return;
    try {
      apply(await api.deleteSource(id));
    } catch (e) {
      setErr(errText(e));
    }
  };

  if (!list) return <div className="page muted">{err ? <Msg kind="err">{err}</Msg> : t('Завантаження…')}</div>;

  return (
    <div className="page">
      <div className="card">
        <h2>{t('Джерела: файли освітньої програми')}</h2>
        <p className="small muted">
          
          {t('Завантажте ОП, навчальний план, силабуси — Word (.docx), PDF з текстом або .txt. Помічник бере з них уривки й складає чернетки полів (кнопка «Заповнити з ОП» на вкладці «Заповнення»). Файли обробляються на цьому ПК і нікуди не надсилаються; у файл переносу .akop вони не входять — на іншому ПК їх треба завантажити заново.')}
        </p>
        <div
          className={`drop ${drag ? 'on' : ''}`}
          onDragOver={(e) => {
            e.preventDefault();
            setDrag(true);
          }}
          onDragLeave={() => setDrag(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDrag(false);
            pick(e.dataTransfer.files);
          }}
        >
          <div>{t('Перетягніть файли сюди або')}</div>
          <button className="primary" onClick={() => input.current?.click()}>
            
            {t('Вибрати файли…')}
          </button>
          <input ref={input} type="file" multiple accept=".docx,.pdf,.txt,.md" style={{ display: 'none' }} onChange={(e) => pick(e.target.files)} />
          <div className="small muted">{t('Скани PDF без розпізнаного тексту не підійдуть. Старий формат .doc спершу збережіть як .docx.')}</div>
        </div>
        {items.length > 0 && (
          <ul className="small">
            {items.map((it, i) => (
              <li key={i}>
                {it.state === 'ok' ? '✓' : it.state === 'dup' ? '＝' : it.state === 'err' ? '✗' : '…'} {it.name} — {it.text}
              </li>
            ))}
          </ul>
        )}
        {err && <Msg kind="err">{err}</Msg>}
      </div>

      <div className="card" style={{ marginTop: 12 }}>
        <h3 style={{ marginTop: 0 }}>
          
          {t('Завантажено:')} {list.docs.length}
          {list.totalChars > 0 && <span className="small muted"> · {list.totalChars.toLocaleString(locale())}  {t('символів тексту')}</span>}
        </h3>
        {list.docs.length === 0 ? (
          <div className="small muted">{t('Поки що порожньо.')}</div>
        ) : (
          <table className="tbl">
            <thead>
              <tr>
                <th>{t('Файл')}</th>
                <th>{t('Тип')}</th>
                <th>{t('Символів')}</th>
                <th>{t('Додано')}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {list.docs.map((d) => (
                <tr key={d.id}>
                  <td>{d.name}</td>
                  <td>{KIND[d.kind] ?? d.kind}</td>
                  <td>{d.chars.toLocaleString(locale())}</td>
                  <td>{fmtDate(d.addedAt)}</td>
                  <td>
                    <button onClick={() => void remove(d.id, d.name)}>{t('Видалити')}</button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
