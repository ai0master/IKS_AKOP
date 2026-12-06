import React from 'react';
import { createRoot } from 'react-dom/client';
import { api } from './api';
import { setLang } from './i18n';
import './styles.css';

// Мову читаємо до завантаження решти модулів: підписи на рівні модулів перекладаються під час першого виконання.
async function start(): Promise<void> {
  try {
    const a = await api.about();
    setLang(a.lang === 'en' ? 'en' : 'uk');
    document.documentElement.lang = a.lang === 'en' ? 'en' : 'uk';
  } catch {
    /* сервер недоступний — лишається українська */
  }
  const { App } = await import('./App');
  createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
      <App />
    </React.StrictMode>,
  );
}
void start();
