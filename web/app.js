// Shell: login, first run, menu, router, header.
import { state, can, h, icon, button, go, api, modal, confirmBox, toast, form, picker, menu, popover, fmt, errorPanel, emptyState } from './ui.js';
import { setUnauthorizedHandler, clearBlobs } from './ui/api.js';
import { blockChanged, blockedText, showNews, signedIn, watchDeveloper } from './developer.js';
import { closeModals, svg } from './ui/dom.js';

// [group, icon, [[page, title, permission, icon], …]]
const MENU = [
  ['داشبورد', 'home', [['dashboard', 'داشبورد', 'dashboard.view', 'home']]],
  ['فروش', 'cart', [['pos', 'صندوق فروش', 'sales.create', 'barcode'], ['sales', 'فاکتورهای فروش', 'sales.view', 'receipt'], ['sales-returns', 'مرجوعی فروش', 'sales.return', 'undo'], ['installments', 'اقساط', 'installments.view', 'calendar'], ['shifts', 'شیفت صندوق', 'shifts.use', 'clock']]],
  ['خرید', 'truck', [['purchases', 'فاکتورهای خرید', 'purchases.view', 'receipt'], ['purchase-orders', 'سفارش خرید', 'purchases.view', 'file'], ['purchase-returns', 'برگشت از خرید', 'purchases.return', 'undo']]],
  ['کالا و انبار', 'box', [['products', 'کالاها', 'products.view', 'tag'], ['labels', 'چاپ بارکد و برچسب', 'products.view', 'barcode'], ['stock', 'موجودی انبار', 'stock.view', 'box'], ['stock-docs', 'ورود، خروج و ضایعات', 'stock.docs', 'sort'], ['transfers', 'انتقال بین انبارها', 'stock.docs', 'swap'], ['stock-count', 'انبارگردانی', 'stock.count', 'check'], ['consignments', 'کالای امانی', 'stock.docs', 'lock']]],
  ['اشخاص', 'users', [['customers', 'مشتریان', 'customers.view', 'users'], ['suppliers', 'تأمین‌کنندگان', 'suppliers.view', 'truck']]],
  ['دریافت و پرداخت', 'wallet', [['receipts', 'دریافت‌ها', 'treasury.view', 'download'], ['payments', 'پرداخت‌ها', 'treasury.view', 'upload'], ['funds', 'صندوق‌ها و بانک‌ها', 'treasury.view', 'bank'], ['checks', 'چک‌ها', 'checks.view', 'money'], ['expenses', 'هزینه و درآمد', 'expenses.view', 'percent']]],
  ['حسابداری', 'book', [['journal', 'اسناد حسابداری', 'accounting.view', 'file'], ['accounts', 'کدینگ حساب‌ها', 'accounting.view', 'filter'], ['ledgers', 'دفاتر', 'accounting.view', 'book'], ['statements', 'صورت‌های مالی', 'accounting.reports', 'chart'], ['periods', 'دوره‌های مالی', 'accounting.close', 'calendar']]],
  ['گزارش‌ها', 'chart', [['month-report', 'گزارش پایان ماه', 'reports.profit', 'calendar'], ['reports', 'همه گزارش‌ها', 'reports.view', 'chart']]],
  ['مدیریت', 'settings', [['users', 'کاربران و دسترسی‌ها', 'users.manage', 'user'], ['settings', 'تنظیمات', 'settings.manage', 'settings'], ['backup', 'پشتیبان‌گیری و به‌روزرسانی', 'backup.manage', 'refresh'], ['activity', 'تاریخچه فعالیت‌ها', 'audit.view', 'history']]],
  ['راهنما', 'help', [['help', 'راهنما', undefined, 'help'], ['about', 'درباره برنامه', undefined, 'info']]],
];
const PAGES = Object.fromEntries(MENU.flatMap(g => g[2]).map(([page, title, permission]) => [page, { title, permission }]));
const TYPES = { product: 'کالا', customer: 'مشتری', supplier: 'تأمین‌کننده', sale: 'فاکتور فروش', purchase: 'فاکتور خرید', receipt: 'دریافت', payment: 'پرداخت', check: 'چک', journal: 'سند حسابداری', page: 'صفحه' };

const root = document.getElementById('app');
let shell = null; // {main, stop}

// ---------- session ----------
function openSession(s) {
  if (s.token) { state.token = s.token; sessionStorage.setItem('token', s.token); }
  state.user = s.user; state.permissions = new Set(s.permissions ?? []); state.settings = s.settings ?? {};
}
function closeSession() {
  state.token = ''; state.user = null; state.permissions = new Set(); state.lookups = {};
  sessionStorage.removeItem('token');
  clearBlobs();
}
const mustChange = s => s.must_change_password ?? !!s.user?.must_change_password;

async function boot() {
  const block = blockedText();
  if (block) return gate('برنامه در دسترس نیست', null, block);
  state.token = sessionStorage.getItem('token') ?? '';
  try {
    if (state.token) {
      try {
        const s = await api.get('/api/me');
        openSession(s);
        return enter(s);
      } catch (e) { if (e.status !== 401) throw e; closeSession(); }
    }
    (await api.get('/api/setup')).needed ? showSetup() : showLogin();
  } catch (e) { root.replaceChildren(h('div', { class: 'gate' }, errorPanel(e.message, boot))); }
}
/** Session is open: ask for a new password when needed, then show the program. */
async function enter(s, typedPassword) {
  if (mustChange(s)) await changePassword({ forced: true, old: typedPassword });
  startShell();
}

function gate(title, sub, body, wide) {
  shell?.stop(); shell = null;
  closeModals();
  document.title = `${title} | طب یار`;
  root.replaceChildren(h('div', { class: 'gate-back' },
    h('main', { class: `gate ${wide ? 'wide' : ''}` }, h('div', { class: 'gate-badge' },
      svg('svg', { viewBox: '0 0 200 400', 'aria-hidden': 'true' }, svg('path', { d: 'M150 -600V215C150 262 176 268 193 300A93 93 0 1 1 100 207A93 93 0 0 1 193 300', pathLength: 1 })),
      h('img', { class: 'gate-logo', src: '/img/logo.jpg', alt: 'طب یار، همیار همیشگی شما' })),
      h('div', { class: 'gate-card' }, h('h1', title), sub && h('p', { class: 'hint' }, sub), body))));
  body.querySelector('input')?.focus();
}
/** A form with one button and an error line above it. send(values) does the work. */
function submitForm(fields, label, send, options) {
  const f = form(fields, options), err = h('p', { class: 'form-error', role: 'alert', hidden: true });
  const btn = button(label, { primary: true, class: 'wide' });
  const submit = async () => {
    if (btn.disabled || !f.validate()) return;
    err.hidden = true; btn.disabled = true; btn.classList.add('busy');
    try { await send(f.values()); } catch (e) {
      err.textContent = e.message; err.hidden = false;
      const pass = f.querySelector('input[type=password]');
      if (pass) { pass.focus(); pass.select(); }
    } finally { btn.disabled = false; btn.classList.remove('busy'); }
  };
  btn.addEventListener('click', submit);
  f.addEventListener('formsubmit', e => { e.stopPropagation(); submit(); });
  return h('div', { class: 'submit-form' }, f, err, btn);
}
const loginFields = username => [
  { name: 'username', label: 'نام کاربری', required: true, value: username, dir: 'ltr', autocomplete: 'username', autocapitalize: 'off' },
  { name: 'password', label: 'رمز عبور', type: 'password', required: true, dir: 'ltr', autocomplete: 'current-password' },
];
function showLogin() {
  gate('ورود', null, submitForm(loginFields(), 'ورود', async v => {
    const s = await api.post('/api/login', v);
    openSession(s);
    await enter(s, v.password);
  }, { columns: 1 }));
}
const newPassword = [
  { name: 'password', label: 'رمز عبور', type: 'password', required: true, dir: 'ltr', hint: 'دست‌کم 6 نویسه', validate: v => v.length < 6 ? 'رمز عبور باید دست‌کم 6 نویسه باشد.' : null },
  { name: 'repeat', label: 'تکرار رمز عبور', type: 'password', required: true, dir: 'ltr', validate: (v, all) => v !== all.password ? 'با رمز عبور یکی نیست.' : null },
];
function excelInput() {
  const name = h('span', { class: 'hint' }), input = h('input', { type: 'file', accept: '.xlsx', hidden: true, onchange: () => { name.textContent = input.files[0]?.name ?? ''; } });
  const el = h('div', { class: 'toolbar' }, button('انتخاب فایل اکسل', { icon: 'excel', onclick: () => input.click() }), name, input);
  Object.defineProperty(el, 'value', { get: () => input.files[0] ?? null });
  return el;
}
function showSetup() {
  gate('راه‌اندازی طب یار', 'این چند مورد فقط همین یک بار پرسیده می‌شود.', submitForm([
    { name: 'shop_name', label: 'نام فروشگاه', required: true },
    { name: 'currency', label: 'واحد پول', type: 'select', required: true, options: [{ value: 'toman', label: 'تومان' }, { value: 'rial', label: 'ریال' }] },
    { name: 'full_name', label: 'نام و نام خانوادگی مدیر', required: true },
    { name: 'username', label: 'نام کاربری', required: true, dir: 'ltr', autocapitalize: 'off', hint: 'برای ورود، با حروف انگلیسی یا عدد' },
    ...newPassword,
    { name: 'excel', label: 'فایل اکسل فروشگاه (اگر دارید)', type: 'custom', span: 'full', input: excelInput, hint: 'کالاها، مشتریان و تأمین‌کنندگان از همین فایل وارد برنامه می‌شوند. بعداً هم می‌توانید این کار را بکنید.',
      validate: f => f && !/\.xlsx$/i.test(f.name) ? 'فقط فایل xlsx پذیرفته می‌شود. فایل را در اکسل با «Save As» از نوع Excel Workbook ذخیره کنید.' : null },
  ], 'شروع کار', async ({ repeat, excel, ...v }) => {
    const s = await api.post('/api/setup', v);
    openSession(s);
    if (excel) { state.startFile = excel; history.replaceState(null, '', '#/start'); }
    await enter(s, v.password);
  }), true);
}

/** Resolves once the password is changed; an optional change can also be cancelled. */
function changePassword({ forced = false, old } = {}) {
  return new Promise(resolve => {
    const body = submitForm([
      !old && { name: 'old', label: 'رمز عبور فعلی', type: 'password', required: true, dir: 'ltr', autocomplete: 'current-password' },
      { ...newPassword[0], label: 'رمز عبور جدید' }, newPassword[1],
    ], 'ذخیره رمز جدید', async v => {
      await api.post('/api/me/password', { old: old ?? v.old, new: v.password });
      dialog.close(); toast('رمز عبور عوض شد.');
    }, { columns: 1 });
    const dialog = modal({ title: 'تغییر رمز عبور', width: 400, locked: forced, onclose: resolve, body: [forced && h('p', 'برای ادامه، یک رمز عبور جدید برای خودتان بگذارید.'), body] });
  });
}

// Session ended while working: log in again on top of the page, so nothing typed is lost.
let asking = false;
setUnauthorizedHandler(() => {
  if (!shell || asking) return;
  asking = true;
  const user = state.user;
  closeSession();
  state.user = user;
  const dialog = modal({
    title: 'دوباره وارد شوید', width: 380, locked: true, onclose: () => { asking = false; },
    body: [h('p', 'زمان ورود شما تمام شده است. اطلاعاتی که وارد کرده‌اید سر جای خود می‌ماند؛ بعد از ورود، کار آخر را تکرار کنید.'), submitForm(loginFields(user?.username), 'ورود', async v => {
      const s = await api.post('/api/login', v);
      openSession(s);
      dialog.close();
      if (mustChange(s) || s.user?.id !== user?.id) await enter(s, v.password);
    }, { columns: 1 })],
  });
  dialog.el.querySelector('input[type=password]').focus();
});

async function logout() {
  await api.post('/api/logout').catch(() => {}); // the session is dropped here in any case
  closeSession();
  history.replaceState(null, '', location.pathname);
  showLogin();
}

// ---------- shell ----------
function startShell() {
  shell?.stop();
  const groups = MENU.map(([title, name, items]) => [title, name, items.filter(i => can(i[2]))]).filter(g => g[2].length);
  // The rail holds the groups, the panel the pages of one group. The tube runs from the logo to the open group, like the stethoscope in the logo.
  const tops = groups.map(([title, name, items], i) => items.length > 1
    ? h('button', { type: 'button', 'aria-expanded': 'false', 'aria-controls': 'nav-pages', onclick: e => { select(i); showNav(true); if (!e.detail) lists[i].querySelector('a').focus(); } }, icon(name, 20), h('span', title))
    : h('a', { href: `#/${items[0][0]}` }, icon(name, 20), h('span', title)));
  const lists = groups.map(([title, name, items]) => h('section', { hidden: true, 'aria-label': title }, h('h2', title),
    items.map(([page, label, , pageIcon]) => h('a', { href: `#/${page}` }, icon(pageIcon), h('span', label))), h('div', { class: 'nav-art' }, icon(name, 230))));
  const tube = svg('path', { class: 'tube' }), pulse = svg('path', { class: 'pulse', pathLength: 100 }), disc = svg('circle', { cx: 43, r: 14.5 });
  const rail = h('div', { class: 'rail' }, h('span', { class: 'mark' }, h('img', { src: '/img/mark.png', alt: '' })), svg('svg', { class: 'tubes', 'aria-hidden': 'true' }, tube, pulse, disc), tops);
  const foot = h('a', { class: 'side-foot', href: '#/about' });
  const side = h('nav', { class: 'sidebar', id: 'sidebar', 'aria-label': 'منوی برنامه' }, rail, h('div', { class: 'nav-pages', id: 'nav-pages' }, lists, foot));
  let shown = -1, current = -1;
  function drawTube() {
    tube.parentNode.style.display = tops[shown] ? '' : 'none'; // a page that is in no group
    if (!tops[shown]) return;
    const r = tops[shown].querySelector('.icon').getBoundingClientRect(), y = Math.round(r.top + r.height / 2 - rail.getBoundingClientRect().top + rail.scrollTop);
    const d = `M70 40C82 40 88 46 88 58L88 ${y - 26}C88 ${y - 8} 78 ${y} 62 ${y}A19 19 0 0 0 24 ${y}A19 19 0 0 0 62 ${y}`;
    tube.setAttribute('d', d); pulse.setAttribute('d', d); disc.setAttribute('cy', y);
  }
  function select(i) {
    if (i === shown) return;
    shown = i;
    lists.forEach((l, k) => { l.hidden = k !== i; });
    tops.forEach((t, k) => t.classList.toggle('on', k === i));
    drawTube();
    if (tops[i] && !matchMedia('(prefers-reduced-motion: reduce)').matches) pulse.animate([{ opacity: 1, strokeDashoffset: 14 }, { opacity: 1, strokeDashoffset: -100 }], { duration: 750, easing: 'ease-in-out' });
  }
  const narrow = matchMedia('(max-width: 900px)');
  const toggle = button('', { icon: 'menu', ghost: true, title: 'منو', class: 'nav-toggle', 'aria-controls': 'sidebar', onclick: () => {
    if (docked()) { frame.classList.add('nav-hidden'); showNav(false); } else if (narrow.matches) showNav(!navOpen()); else { frame.classList.remove('nav-hidden'); showNav(false); }
  } });
  // Docked: the panel stands beside the page. Otherwise it opens over the page (nav-open), and always so on a page that is alone in its group.
  const docked = () => !narrow.matches && !frame.classList.contains('nav-hidden') && !frame.classList.contains('solo');
  const navOpen = () => frame.classList.contains('nav-open');
  const showNav = open => {
    frame.classList.toggle('nav-open', open && !docked());
    if (!open) select(current);
    const visible = docked() || navOpen();
    toggle.setAttribute('aria-expanded', visible); tops.forEach((t, k) => t.matches('button') && t.setAttribute('aria-expanded', visible && k === shown));
  };

  const search = picker({
    placeholder: 'جستجو در برنامه (F3)', 'aria-label': 'جستجو در برنامه', class: 'global-search', clearOnPick: true,
    search: async q => q ? (await api.get('/api/search', { q }) ?? []).map((r, i) => ({ ...r, id: i + 1, sub: [TYPES[r.type] ?? r.type, fmt.date(r.sub) || r.sub].filter(Boolean).join(' · ') })) : [],
    onpick: r => { if (r) leave(r.link); },
  });
  const badgeEl = h('span', { class: 'bell-count', hidden: true }), bell = button('', { icon: 'bell', ghost: true, title: 'اعلان‌ها', class: 'bell', 'aria-haspopup': 'dialog', onclick: openBell });
  bell.append(badgeEl);
  const userBtn = button('', { icon: 'user', ghost: true, title: 'حساب کاربری', class: 'user', 'aria-haspopup': 'menu', onclick: () => menu(userBtn, [
    { label: 'تغییر رمز عبور', icon: 'lock', run: () => { changePassword(); } }, { label: 'خروج از حساب', icon: 'logout', run: logout }]) });
  userBtn.classList.remove('icon-only');
  userBtn.append(h('span', state.user?.full_name || state.user?.username || ''));
  // A form page (…/new, …/edit) that was typed in is not left by a click on a link without a question.
  let typed = false;
  const main = h('main', { id: 'main', tabindex: -1, oninput: e => { if (e.isTrusted && /\/(new|edit)(\?|$)/.test(location.hash)) typed = true; } });
  const mayLeave = async () => !typed || confirmBox('این فرم ذخیره نشده است. بدون ذخیره از آن خارج می‌شوید؟', { okLabel: 'خروج بدون ذخیره', danger: true });
  const leave = async hash => { if (await mayLeave()) go(hash); };
  const links = e => {
    const a = typed && !e.ctrlKey && !e.shiftKey && e.target.closest?.('a[href^="#/"]:not([target])');
    if (a) { e.preventDefault(); e.stopPropagation(); leave(a.hash); }
  };
  const frame = h('div', { class: 'shell' }, side, h('div', { class: 'scrim', onclick: () => showNav(false) }),
    h('header', { class: 'topbar' }, toggle, h('span', { class: 'shop' }), search, h('div', { class: 'top-actions' }, bell, userBtn)), main);

  const paintShop = () => {
    frame.querySelector('.shop').textContent = state.settings.shop_name || 'طب یار';
    foot.textContent = state.settings.app_version ? `طب یار، نسخه ${state.settings.app_version}` : 'طب یار';
  };

  let notes = [], closeBell = null;
  async function loadNotes() {
    try { notes = await api.get('/api/notifications') ?? []; } catch { return; } // the next round tries again
    badgeEl.hidden = !notes.length; badgeEl.textContent = notes.length > 99 ? '99+' : notes.length;
    bell.setAttribute('aria-label', notes.length ? `اعلان‌ها، ${notes.length} مورد` : 'اعلان‌ها');
  }
  function openBell() {
    if (closeBell) return closeBell();
    const box = h('div', { class: 'notes', role: 'dialog', 'aria-label': 'اعلان‌ها', tabindex: -1 });
    const draw = () => box.replaceChildren(h('h2', 'اعلان‌ها'), notes.length ? h('ul', notes.map(n => h('li',
      h(n.link ? 'a' : 'div', { class: 'note', href: n.link || null, onclick: () => { if (n.link) closeBell?.(); } }, h('strong', n.title), n.body && h('span', n.body), h('small', fmt.dateTime(n.created_at))),
      button('', { icon: 'check', ghost: true, title: 'دیدم، بردار', run: async () => { await api.post(`/api/notifications/${n.id}/dismiss`); await loadNotes(); draw(); box.focus(); } })))) : emptyState('اعلان جدیدی نیست.'));
    draw();
    closeBell = popover(bell, box, { onclose: () => { closeBell = null; } });
    box.addEventListener('keydown', e => { if (e.key === 'Escape') { e.preventDefault(); closeBell(); bell.focus(); } });
    box.focus();
    loadNotes().then(() => { if (closeBell) draw(); });
  }

  let cleanup = null, turn = 0;
  async function route() {
    if (blockChanged(true)) return;
    const me = ++turn;
    typed = false;
    closeModals();
    if (cleanup) { try { cleanup(); } catch (e) { console.error(e); } cleanup = null; }
    const [path, query = ''] = location.hash.replace(/^#\/?/, '').split('?');
    const [page = '', ...rest] = path.split('/').filter(Boolean).map(s => { try { return decodeURIComponent(s); } catch { return s; } });
    if (!page) { showNav(false); const first = ['dashboard', 'pos', 'stock'].find(x => can(PAGES[x].permission)) ?? groups[0][2][0][0]; return first !== 'help' ? location.replace(`#/${first}`) : main.replaceChildren(emptyState('هنوز هیچ دسترسی‌ای به شما داده نشده است. از مدیر فروشگاه بخواهید دسترسی بدهد.')); }
    for (const a of side.querySelectorAll('section a, .rail a')) a.hash === `#/${page}` ? a.setAttribute('aria-current', 'page') : a.removeAttribute('aria-current');
    current = groups.findIndex(g => g[2].some(i => i[0] === page));
    tops.forEach((t, k) => t.classList.toggle('here', k === current));
    frame.classList.toggle('solo', !(groups[current]?.[2].length > 1));
    showNav(false);
    const el = h('div', { class: `page page-${page}` });
    const slow = setTimeout(() => el.replaceChildren(h('div', { class: 'loading' }, 'در حال بارگذاری…')), 250);
    main.replaceChildren(el); main.scrollTop = 0; main.focus({ preventScroll: true });
    try {
      if (!/^[a-z][a-z0-9-]*$/.test(page)) throw Object.assign(new Error(), { missing: true });
      if (!can(PAGES[page]?.permission)) { el.replaceChildren(errorPanel('شما به این بخش دسترسی ندارید.')); return; }
      const file = `./pages/${page}.js`;
      const module = (await import(file).catch(async e => { // a failed import stays cached: ask again under another address
        const res = await fetch(file, { method: 'HEAD' }).catch(() => null);
        if (res?.status === 404) throw Object.assign(new Error(), { missing: true });
        return import(`${file}?retry=${Date.now()}`).catch(() => { throw e; });
      })).default;
      if (me !== turn) return;
      clearTimeout(slow); el.replaceChildren();
      document.title = `${module.title ?? PAGES[page]?.title ?? ''} | ${state.settings.shop_name || 'طب یار'}`;
      const out = await module.render(el, { id: rest[0], path: rest, query: Object.fromEntries(new URLSearchParams(query)) });
      if (typeof out === 'function') { if (me === turn) cleanup = out; else out(); }
    } catch (e) {
      if (me !== turn) return;
      if (!e.missing) console.error(e);
      el.replaceChildren(errorPanel(e.missing ? 'این صفحه پیدا نشد.' : e.name === 'ApiError' ? e.message : `این صفحه باز نشد. (${e.message})`, e.missing ? null : route));
    } finally { clearTimeout(slow); }
    if (me === turn) showNews(); // not before: opening a page closes every dialog
  }

  const keys = e => {
    if (e.key === 'F5' || e.ctrlKey && e.code === 'KeyR') { // reads the page again; a real reload would drop an open form
      e.preventDefault();
      if (!e.repeat && !document.querySelector('dialog[open]')) mayLeave().then(ok => ok && route());
      return;
    }
    if (e.ctrlKey || e.altKey || e.metaKey || document.querySelector('dialog[open]')) return;
    if (e.key === 'F2' && can('sales.create')) { e.preventDefault(); leave('#/pos'); }
    if (e.key === 'F3') { e.preventDefault(); search.focus(); search.control.select(); }
    if (e.key === 'Escape' && navOpen()) { const from = side.contains(document.activeElement) && tops[shown]; showNav(false); narrow.matches ? toggle.focus() : from && from.focus(); }
  };
  const onNarrow = () => { frame.classList.remove('nav-hidden'); showNav(false); };
  const poll = setInterval(loadNotes, 300000);
  addEventListener('hashchange', route); addEventListener('settingschange', paintShop); document.addEventListener('keydown', keys); document.addEventListener('click', links, true); narrow.addEventListener('change', onNarrow);
  shell = { stop() {
    turn++;
    if (cleanup) { try { cleanup(); } catch (e) { console.error(e); } }
    clearInterval(poll); closeModals();
    removeEventListener('hashchange', route); removeEventListener('settingschange', paintShop); document.removeEventListener('keydown', keys); document.removeEventListener('click', links, true); narrow.removeEventListener('change', onNarrow);
  } };
  paintShop(); onNarrow();
  root.replaceChildren(frame);
  new ResizeObserver(drawTube).observe(rail);
  loadNotes(); signedIn(); route();
}

watchDeveloper(boot).then(boot);
