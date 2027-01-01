// What the developer has to say on this computer: a message, a required update, a block. See internal/report.
import { h, api, button, can, fmt, modal, toast, form } from './ui.js';

let data = { enabled: false }, touched = false, postponed = false, began = 0, shown = false, onBlock = null;
export const developer = () => data;

const pick = t => t?.fa || t?.en || '';
const plain = text => h('p', { dir: 'auto', style: { whiteSpace: 'pre-line', overflowWrap: 'anywhere' } }, text);

/** The program has just started, or its first page is open, and nobody is in the middle of something. */
const calm = () => !touched && !document.querySelector('dialog[open]') && (performance.now() - began < 20000 || /^(#\/(dashboard)?)?$/.test(location.hash));
addEventListener('input', () => { touched = true; });
addEventListener('hashchange', () => { touched = false; });

/** Asks the program for news every two minutes, and soon after the start, when the first answer arrives. boot() shows or lifts the block. */
export async function watchDeveloper(boot) {
  await load();
  onBlock = boot;
  for (const ms of [3000, 12000]) setTimeout(load, ms);
  setInterval(load, 120000);
}
async function load() {
  try { data = await api.get('/api/developer'); } catch { return; } // the next round tries again
  if (!blockChanged(calm())) showNews();
}
/** Shows or lifts the block. A new block waits until nothing is left unsaved: now = the page is being left anyway. */
export function blockChanged(now) {
  if (!onBlock || !!data.blocked === shown || data.blocked && !now) return false;
  onBlock();
  return true;
}
/** For boot(): what to show in place of the program, or null. */
export function blockedText() {
  shown = !!data.blocked;
  return shown ? h('div', { class: 'stack', style: { textAlign: 'center' } }, h('p', 'این دستگاه توسط سازنده مسدود شده است.'), h('p', { class: 'hint' }, 'کد دستگاه: ', h('span', { class: 'ltr' }, data.code))) : null;
}

/** Somebody has just signed in. */
export function signedIn() { touched = false; began = performance.now(); }
export function showNews() {
  if (data.blocked || !document.querySelector('.topbar') || !calm()) return;
  if (data.update?.required && !postponed) return requireUpdate();
  const a = data.announcements?.[0];
  if (!a) return;
  modal({ title: pick(a.title) || 'پیام سازنده برنامه', width: 480, body: plain(pick(a.body)), actions: [{ label: 'متوجه شدم', primary: true }], onclose: async () => {
    data.announcements = data.announcements.filter(x => x !== a);
    try { await api.post('/api/developer/seen', { id: a.id }); } catch { /* it comes again the next time */ }
    showNews();
  } });
}

function requireUpdate() {
  postponed = true; // asked once in each run
  let stopped = false;
  const status = h('p', { class: 'hint', role: 'status' }), later = button('فعلاً ادامه می‌دهم', { onclick: () => { stopped = true; m.close(); } });
  const may = can('backup.manage');
  later.hidden = may;
  const update = button('به‌روزرسانی', { primary: true, icon: 'download', run: async () => {
    later.hidden = false; // a slow download must not lock anyone out; it goes on and is installed at the next start
    try { await installNewest(text => { status.textContent = text; }, () => { if (!stopped) later.hidden = true; return stopped; }); }
    catch (e) { status.textContent = `${e.message} می‌توانید فعلاً با همین نسخه کار کنید.`; later.hidden = false; }
  } });
  const m = modal({ title: 'به‌روزرسانی لازم است', locked: true, width: 480, body: h('div', { class: 'stack' },
    plain(pick(data.update.message) || 'برای ادامه کار، نسخه جدید برنامه را نصب کنید.'), data.update.latest && h('p', { class: 'hint' }, 'نسخه جدید: ', h('span', { class: 'ltr' }, data.update.latest)), may ? status : plain('برنامه را ببندید و دوباره باز کنید تا نسخه جدید نصب شود، یا از مدیر برنامه بخواهید آن را نصب کند.'), h('div', { class: 'toolbar' }, may && update, later)) });
}
/** Runs the normal updater to its end; the program then restarts. stopped() is asked once, just before the installation. */
async function installNewest(say, stopped) {
  const state = async () => (await api.get('/api/update')).state;
  let s = await state();
  if (s.phase !== 'ready' && s.phase !== 'downloading') {
    say('در حال بررسی نسخه جدید…');
    if (!(await api.post('/api/update/check')).release) throw new Error('نسخه جدید هنوز برای دریافت آماده نیست.');
    s = await state();
    if (s.phase !== 'ready' && s.phase !== 'downloading') { // the program may have begun by itself meanwhile
      await api.post('/api/update/download');
      s = await state();
    }
  }
  while (s.phase === 'downloading') {
    say(`در حال دریافت نسخه جدید: ${fmt.num(Math.round(100 * s.done / (s.total || 1)))}٪`);
    await new Promise(r => setTimeout(r, 500));
    s = await state();
  }
  if (s.phase !== 'ready') throw new Error(s.error || 'نسخه جدید دریافت نشد.');
  if (stopped()) return;
  say('در حال پشتیبان‌گیری و نصب…');
  await api.post('/api/update/apply');
  say('نسخه جدید نصب شد. برنامه بسته و چند ثانیه بعد دوباره باز می‌شود.');
  await new Promise(() => {}); // the button stays busy until the program closes
}

/** The developer's words about the new version, for the update card. */
export const updateMessage = () => pick(data.update?.message);

export const PRIVACY = 'این برنامه نام دستگاه، یک کد دستگاه، نسخه برنامه و زمان آخرین استفاده را برای سازنده می‌فرستد. اگر برنامه از کار بیفتد، یک گزارش فنی خطا هم ارسال می‌شود. اطلاعات خود شما ارسال نمی‌شود.';

export function askFeedback() {
  const f = form([
    { name: 'text', label: 'متن بازخورد', type: 'textarea', required: true, rows: 6, maxlength: 4000 },
    { name: 'contact', label: 'راه تماس (اختیاری)', maxlength: 200, hint: 'اگر جواب می‌خواهید، شماره یا ایمیل خود را بنویسید.' },
  ], { columns: 1 });
  modal({ title: 'ارسال بازخورد', width: 480, body: f, actions: [{ label: 'ارسال', primary: true, run: async close => {
    if (!f.validate()) return;
    const { sent } = await api.post('/api/developer/feedback', f.values());
    close();
    toast(sent ? 'ارسال شد.' : 'وقتی اینترنت وصل شود ارسال می‌شود.', sent ? 'ok' : 'info');
  } }, { label: 'انصراف' }] });
}
