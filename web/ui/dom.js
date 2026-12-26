// Elements, icons, overlays and layout blocks.
import { norm, state } from './format.js';

// '1405-1001' after a Persian word would be drawn as '1001-1405'; a left-to-right mark in front keeps the parts in order.
const keepOrder = text => text.replace(/(?<![\w۰-۹\u200e-])[\d۰-۹]+(?:-[\d۰-۹]+)+/g, '\u200e$&');
const add = (el, kids) => {
  for (const k of kids) {
    if (Array.isArray(k)) add(el, k);
    else if (k instanceof Node) el.append(k);
    else if (k !== null && k !== undefined && k !== false && k !== true) el.append(/^(style|script|textarea|pre)$/i.test(el.tagName) ? String(k) : keepOrder(String(k)));
  }
  return el;
};
function setProps(el, props) {
  for (const [k, v] of Object.entries(props ?? {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2).toLowerCase(), v);
    else if (k === 'style' && typeof v === 'object') for (const [p, x] of Object.entries(v)) p.startsWith('--') ? el.style.setProperty(p, x) : (el.style[p] = x);
    else if (k === 'dataset') Object.assign(el.dataset, v);
    else if (k === 'value' || k === 'checked') continue;
    else el.setAttribute(k === 'className' ? 'class' : k, v === true ? '' : v);
  }
}
/** Creates an element. Text children are always text, never markup. */
export function h(tag, props, ...children) {
  const el = document.createElement(tag);
  if (props && (props instanceof Node || typeof props !== 'object' || Array.isArray(props))) { children.unshift(props); props = null; }
  setProps(el, props);
  add(el, children);
  if (props?.value !== undefined && props.value !== null) el.value = props.value; // after the children, for <select>
  if (props?.checked !== undefined) el.checked = !!props.checked;
  return el;
}
/** Like h, for SVG elements. */
export function svg(tag, props, ...children) {
  const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
  setProps(el, props);
  return add(el, children);
}
let ids = 0;
export const uid = () => `u${++ids}`;

const ICONS = {
  home: 'M3 11l9-8 9 8M5 9.5V21h14V9.5M10 21v-6h4v6', cart: 'M3 4h2.5l2.6 11h10l2.4-8H6.5M9.5 20a1 1 0 1 0 .01 0M17 20a1 1 0 1 0 .01 0',
  truck: 'M2 6h12v11H2zM14 10h4l4 4v3h-8zM6.5 17a2 2 0 1 0 .01 0M17.5 17a2 2 0 1 0 .01 0', box: 'M12 3l9 4.5v9L12 21l-9-4.5v-9zM3 7.5l9 4.5 9-4.5M12 12v9',
  users: 'M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8M2 21c0-4 3-6.5 7-6.5s7 2.5 7 6.5M16 3.5a4 4 0 0 1 0 7M18.5 15c2.3 1 3.5 3 3.5 6', user: 'M12 12a4.5 4.5 0 1 0 0-9 4.5 4.5 0 0 0 0 9M3.5 21c0-4.5 3.7-6.5 8.5-6.5s8.5 2 8.5 6.5',
  wallet: 'M3 7a2 2 0 0 1 2-2h13v4M3 7v11a2 2 0 0 0 2 2h16V9H5a2 2 0 0 1-2-2M17 14.5h.01', bank: 'M3 9l9-6 9 6zM5 9v9M10 9v9M14 9v9M19 9v9M3 21h18M3 18h18',
  book: 'M4 5a2 2 0 0 1 2-2h14v15H6a2 2 0 0 0-2 2zM4 20a1.5 1.5 0 0 0 2 1h14v-3M8 7h8', chart: 'M4 3v18h17M8 17v-5M13 17V7M18 17v-8',
  settings: 'M12 15.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7M12 2.5v3M12 18.5v3M2.5 12h3M18.5 12h3M5.3 5.3l2.1 2.1M16.6 16.6l2.1 2.1M18.7 5.3l-2.1 2.1M7.4 16.6l-2.1 2.1',
  plus: 'M12 5v14M5 12h14', minus: 'M5 12h14', close: 'M6 6l12 12M18 6L6 18', check: 'M4.5 12.5l5 5 10-11', edit: 'M4 20h4L19.5 8.5a2.1 2.1 0 0 0-4-4L4 16zM13.5 6.5l4 4',
  trash: 'M4 7h16M9 7V4h6v3M6 7l1 14h10l1-14M10 11v6M14 11v6', print: 'M7 9V3h10v6M7 18H4a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1h16a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1h-3M7 14h10v7H7z',
  search: 'M10.5 17.5a7 7 0 1 0 0-14 7 7 0 0 0 0 14M15.5 15.5L21 21', bell: 'M6 16V10a6 6 0 0 1 12 0v6l2 2H4zM10 21h4', menu: 'M4 6h16M4 12h16M4 18h16', more: 'M5 11.3a.7.7 0 1 0 .01 0M12 11.3a.7.7 0 1 0 .01 0M19 11.3a.7.7 0 1 0 .01 0',
  'chevron-down': 'M6 9l6 6 6-6', 'chevron-up': 'M6 15l6-6 6 6', 'chevron-left': 'M15 5l-7 7 7 7', 'chevron-right': 'M9 5l7 7-7 7', 'arrow-left': 'M20 12H4M10 6l-6 6 6 6', 'arrow-right': 'M4 12h16M14 6l6 6-6 6',
  calendar: 'M4 6h16v15H4zM4 10.5h16M8 3v4M16 3v4', clock: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18M12 7v5.5l3.5 2', history: 'M4 5v5h5M4.5 10a8.5 8.5 0 1 1-1 4.5M12 8v4.5l3 2',
  download: 'M12 4v11M7 11l5 5 5-5M4 20h16', upload: 'M12 16V5M7 9l5-5 5 5M4 20h16', file: 'M6 3h8l5 5v13H6zM14 3v5h5', excel: 'M6 3h8l5 5v13H6zM14 3v5h5M9.5 12l5 6M14.5 12l-5 6', image: 'M3 5h18v14H3zM3 16l5-5 5 5 3-3 5 5M15.5 9h.01', paperclip: 'M20 11.5l-8 8a5 5 0 0 1-7-7l8.5-8.5a3.3 3.3 0 0 1 4.7 4.7L9.8 17a1.6 1.6 0 0 1-2.3-2.3L15 7.3',
  eye: 'M2 12c2.5-4.5 6-7 10-7s7.5 2.5 10 7c-2.5 4.5-6 7-10 7s-7.5-2.5-10-7M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6', ban: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18M5.7 5.7l12.6 12.6', undo: 'M8 5L3 10l5 5M3 10h11a6 6 0 0 1 0 12h-3', refresh: 'M20 5v5h-5M19.5 10a8 8 0 1 0 .5 4',
  sort: 'M8 9l4-4 4 4M8 15l4 4 4-4', filter: 'M3 5h18l-7 8.5V20l-4-2v-4.5z', swap: 'M7 4L3 8l4 4M3 8h14M17 12l4 4-4 4M21 16H7', copy: 'M9 9h11v12H9zM5 15H4V3h11v2', tag: 'M3 12V4a1 1 0 0 1 1-1h8l9 9-9 9zM7.5 7.5h.01', barcode: 'M4 5v14M7 5v14M10.5 5v14M13 5v14M17 5v14M20 5v14',
  receipt: 'M5 3v18l2.5-2 2.3 2 2.2-2 2.2 2 2.3-2 2.5 2V3zM9 8h6M9 12h6', money: 'M2 6h20v12H2zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6M5.5 12h.01M18.5 12h.01', percent: 'M19 5L5 19M7 9a2 2 0 1 0 0-4 2 2 0 0 0 0 4M17 19a2 2 0 1 0 0-4 2 2 0 0 0 0 4',
  lock: 'M5 11h14v10H5zM8 11V7.5a4 4 0 0 1 8 0V11', logout: 'M14 4H5v16h9M10 12h11M17 8l4 4-4 4', alert: 'M12 3.5l9.5 17h-19zM12 10v4.5M12 17.5h.01', help: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18M14.6 9.6a2.6 2.6 0 1 0-4.1 2.1c.9.6 1.5 1.1 1.5 2.1M12 16.9h.01', info: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18M12 11v5.5M12 7.5h.01',
  phone: 'M5 3h4l2 5-2.5 1.5a11 11 0 0 0 6 6L16 13l5 2v4a2 2 0 0 1-2 2A16 16 0 0 1 3 5a2 2 0 0 1 2-2', star: 'M12 3l2.8 5.8 6.2.900-4.5 4.4 1.1 6.3-5.6-3-5.6 3 1.1-6.3L3 9.7l6.2-.9z', pause: 'M8 5v14M16 5v14', play: 'M7 4l12 8-12 8z', dot: 'M12 12h.01',
};
/** Stroke icon. Names: home cart truck box users user wallet bank book chart settings plus minus close check edit trash print search bell menu more
 *  chevron-down/up/left/right arrow-left/right calendar clock history download upload file excel image paperclip eye ban undo refresh sort filter swap
 *  copy tag barcode receipt money percent lock logout alert info phone star pause play */
export function icon(name, size = 18) {
  if (!ICONS[name]) console.warn('icon not found:', name);
  return svg('svg', { viewBox: '0 0 24 24', width: size, height: size, class: 'icon', 'aria-hidden': 'true' }, svg('path', { d: ICONS[name] ?? ICONS.dot }));
}

/** Navigates; going to the address already open renders it again. */
export function go(hash) {
  const to = hash.startsWith('#') ? hash : '#' + hash;
  if (location.hash === to) window.dispatchEvent(new HashChangeEvent('hashchange'));
  else location.hash = to;
}

/** Button. o: {primary, danger, ghost, icon, title, disabled, run: async fn (wrapped in busy), onclick, …attributes}. No label: icon only, title is read out. */
export function button(label, { primary, danger, ghost, icon: name, run, class: cls = '', title, ...rest } = {}) {
  const el = h('button', { type: 'button', title, 'aria-label': label ? null : title, ...rest,
    class: ['btn', primary && 'primary', danger && 'danger', ghost && 'ghost', !label && 'icon-only', cls].filter(Boolean).join(' ') }, name && icon(name), label);
  if (run) el.addEventListener('click', e => busy(el, () => run(e)));
  return el;
}
/** Accepts a node or {label, primary, danger, icon, run}. */
const toButton = a => !a || a instanceof Node ? a : button(a.label, a);

// ---------- overlays ----------
const topDialog = () => [...document.querySelectorAll('dialog[open]')].at(-1) ?? null;
const layer = () => topDialog() ?? document.body;

const openPopovers = new Set();
/** Shows `el` in the top layer under `anchor`; follows scrolling. Returns a close function. Clicking outside calls `onclose`. */
export function popover(anchor, el, { matchWidth = false, onclose, parent = anchor.closest('dialog') ?? document.body } = {}) {
  el.setAttribute('popover', 'manual');
  if (!el.isConnected) parent.append(el);
  el.showPopover();
  const place = () => {
    const a = anchor.getBoundingClientRect(), gap = 4;
    if (matchWidth) el.style.minWidth = `${a.width}px`;
    const { offsetWidth: w, offsetHeight: ht } = el, below = innerHeight - a.bottom - gap;
    el.style.left = `${Math.max(8, Math.min(a.right - w, innerWidth - w - 8))}px`;
    el.style.top = `${below < ht && a.top > below ? Math.max(8, a.top - ht - gap) : a.bottom + gap}px`;
  };
  const outside = e => { if (!el.contains(e.target) && !anchor.contains(e.target)) close(); };
  const close = () => {
    openPopovers.delete(close);
    removeEventListener('scroll', place, true); removeEventListener('resize', place); document.removeEventListener('pointerdown', outside, true);
    observer.disconnect();
    if (el.isConnected) { el.hidePopover(); el.remove(); }
    const f = onclose; onclose = null; f?.();
  };
  openPopovers.add(close);
  const observer = new ResizeObserver(place);
  observer.observe(el);
  addEventListener('scroll', place, true); addEventListener('resize', place); document.addEventListener('pointerdown', outside, true);
  place();
  return close;
}

/** Drop-down menu under a button. items: [{label, icon, danger, run}] */
export function menu(anchor, items) {
  const list = h('div', { class: 'menu', role: 'menu' }, items.filter(Boolean).map(i =>
    h('button', { type: 'button', role: 'menuitem', class: i.danger ? 'danger' : '', onclick: async () => {
      close(); anchor.focus();
      try { await i.run(); } catch (e) { fail(e); }
    } }, i.icon && icon(i.icon, 16), h('span', i.label))));
  const close = popover(anchor, list, { onclose: () => anchor.setAttribute('aria-expanded', 'false') });
  anchor.setAttribute('aria-expanded', 'true');
  list.addEventListener('keydown', e => {
    const all = [...list.children], at = all.indexOf(document.activeElement);
    if (e.key === 'Escape' || e.key === 'Tab') { close(); anchor.focus(); if (e.key === 'Tab') return; }
    else if (e.key === 'ArrowDown') all[(at + 1) % all.length].focus();
    else if (e.key === 'ArrowUp') all.at(at - 1).focus();
    else return;
    e.preventDefault(); e.stopPropagation();
  });
  list.firstChild?.focus();
  return close;
}

let toasts;
function dockToasts() { // toasts live inside the top dialog, so they stay clickable and are read out
  if (!toasts?.childElementCount) return;
  layer().append(toasts);
  if (toasts.matches(':popover-open')) toasts.hidePopover();
  toasts.showPopover();
}
export function toast(text, tone = 'ok') {
  toasts ??= h('div', { class: 'toasts', popover: 'manual' });
  const box = h('div', { class: `toast ${tone}`, role: tone === 'error' ? 'alert' : 'status' }, icon({ ok: 'check', error: 'alert' }[tone] ?? 'info'), h('span', text),
    h('button', { type: 'button', 'aria-label': 'بستن پیام', onclick: () => box.remove() }, icon('close', 14)));
  for (const old of [...toasts.children]) if (old.textContent === box.textContent) old.remove();
  toasts.append(box);
  dockToasts();
  setTimeout(() => box.remove(), tone === 'error' ? 9000 : 4000);
}
const fail = e => {
  if (e.status === 401 && document.querySelector('dialog[open]')) return; // the login dialog already says it
  if (!e.message || e.name !== 'ApiError') console.error(e); toast(e.name === 'ApiError' || e.user ? e.message : 'خطای غیرمنتظره: ' + (e.message ?? e), 'error');
};

/** Runs fn with the button disabled; shows any error as a toast and returns undefined then. */
export async function busy(btn, fn) {
  if (btn?.disabled) return;
  const focused = document.activeElement === btn;
  if (btn) { btn.disabled = true; btn.classList.add('busy'); btn.setAttribute('aria-busy', 'true'); }
  try { return await fn(); } catch (e) { fail(e); } finally {
    if (btn) {
      btn.disabled = false; btn.classList.remove('busy'); btn.removeAttribute('aria-busy');
      if (focused && btn.isConnected && document.activeElement === document.body) btn.focus();
    }
  }
}

const openModals = [];
/** Closes every open menu and modal; the router calls it on navigation. */
export function closeModals() {
  for (const close of openPopovers) close();
  for (const m of [...openModals].reverse()) if (!m.locked) m.close();
}

/** Modal dialog. Esc and the corner button close it (Esc asks first once a form() inside was changed). An action without run just closes;
 *  a run that throws shows the error and keeps the dialog open; call close() yourself when done. Extra options: onclose, locked (cannot be dismissed). Returns {close, el}. */
export function modal({ title, body, width = 560, actions = [], onclose, locked = false }) {
  const id = uid(), buttons = actions.map(a => {
    const b = button(a.label, { primary: a.primary, danger: a.danger, icon: a.icon });
    b.addEventListener('click', () => a.run ? busy(b, () => a.run(close)) : close());
    return b;
  });
  const content = h('div', { class: 'modal-body' }, body);
  const el = h('dialog', { class: 'modal', 'aria-labelledby': id, style: { width: typeof width === 'number' ? `${width}px` : width } },
    h('header', h('h2', { id }, title), !locked && button('', { icon: 'close', ghost: true, title: 'بستن', onclick: () => close() })),
    content, buttons.length ? h('footer', buttons) : null);
  const me = { close, el, locked };
  let dirty = false, closed = false;
  function close() {
    if (closed) return;
    closed = true;
    openModals.splice(openModals.indexOf(me), 1);
    if (toasts && el.contains(toasts)) document.body.append(toasts);
    el.close(); el.remove();
    dockToasts();
    onclose?.();
  }
  const escape = async e => {
    e.preventDefault();
    if (e.type === 'keydown') e.stopPropagation();
    if (!locked && (!dirty || await confirmBox('تغییرات این فرم ذخیره نشده است. بدون ذخیره بسته شود؟', { okLabel: 'بستن بدون ذخیره', danger: true }))) close();
  };
  el.addEventListener('keydown', e => { if (e.key === 'Escape' && !e.defaultPrevented) escape(e); });
  el.addEventListener('cancel', e => { if (e.target === el) escape(e); });
  content.addEventListener('input', e => { if (e.isTrusted && e.target.closest('.form')) dirty = true; });
  el.addEventListener('formsubmit', () => buttons[actions.findIndex(a => a.primary || a.danger)]?.click());
  document.body.append(el);
  openModals.push(me);
  el.showModal();
  dockToasts();
  (content.querySelector('input:not([type=file]),select,textarea') ?? buttons.find((b, i) => actions[i].primary || actions[i].danger) ?? el).focus();
  return me;
}

/** Asks a question. Resolves to false or {reason}. Extra options: title, okLabel. With reason:true the reason must be written. */
export function confirmBox(text, { danger = false, reason = false, title = 'تأیید', okLabel = 'تأیید' } = {}) {
  return new Promise(resolve => {
    let answer = false;
    const id = uid(), input = h('input', { id, class: 'input', type: 'text', autocomplete: 'off', oninput: () => { input.removeAttribute('aria-invalid'); err.hidden = true; } });
    const err = h('p', { class: 'field-error', hidden: true }, 'دلیل را بنویسید.');
    input.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); input.dispatchEvent(new CustomEvent('formsubmit', { bubbles: true })); } });
    modal({
      title, width: 420, onclose: () => resolve(answer),
      body: [h('p', { class: 'confirm-text' }, text), reason && h('div', { class: 'field' }, h('label', { for: id }, 'دلیل', h('span', { class: 'req' }, ' *')), input, err)],
      actions: [{ label: okLabel, primary: !danger, danger, run: async close => {
        const why = input.value.trim();
        if (reason && !why) { err.hidden = false; input.setAttribute('aria-invalid', 'true'); input.focus(); return; }
        answer = { reason: why };
        close();
      } }, { label: 'انصراف' }],
    });
  });
}

// ---------- layout blocks ----------
export const badge = (text, tone = 'muted') => h('span', { class: `badge ${tone}` }, text);
export const card = (title, ...children) => h('section', { class: 'card' }, title && h('h2', title), children);
export const toolbar = (...children) => h('div', { class: 'toolbar' }, children.flat().map(toButton));
/** Extra option: link ('#/…') makes the tile clickable. */
export const statTile = ({ label, value, sub, tone, link }) => h(link ? 'a' : 'div', { class: `stat ${tone ?? ''}`, href: link },
  h('div', { class: 'stat-label' }, label), h('div', { class: 'stat-value' }, value), sub && h('div', { class: 'stat-sub' }, sub));
/** actions: nodes or {label, primary, icon, run}. */
export const pageHead = (title, { sub, actions = [] } = {}) => h('div', { class: 'page-head' }, h('div', h('h1', title), sub && h('p', sub)), h('div', { class: 'page-actions' }, actions.map(toButton)));
/** action: a node or {label, run}. */
export const emptyState = (text, action) => h('div', { class: 'empty' }, icon('file', 28), h('p', text), toButton(action));
export const errorPanel = (text, retry) => h('div', { class: 'empty error', role: 'alert' }, icon('alert', 28), h('p', text), retry && button('تلاش دوباره', { icon: 'refresh', onclick: retry }));

/** Tabs. render(el) runs the first time a tab opens (it may fill el or return a node). Extra: o.value first tab, o.onchange(key);
 *  the element has .value (get/set) and .refresh(key) to render a tab again. */
export function tabs(items, { value = items[0]?.key, onchange } = {}) {
  const panels = new Map(), base = uid();
  const heads = items.map(t => h('button', { type: 'button', role: 'tab', id: `${base}-${t.key}`, onclick: () => select(t.key) }, t.label));
  const box = h('div', { class: 'tab-panels' }), el = h('div', { class: 'tabs' }, h('div', { class: 'tab-list', role: 'tablist', onkeydown: move }, heads), box);
  async function draw(key) {
    const panel = panels.get(key);
    panel.replaceChildren();
    try {
      const out = await items.find(t => t.key === key).render(panel);
      if (out instanceof Node && out !== panel) panel.append(out);
    } catch (e) { console.error(e); panel.replaceChildren(errorPanel(e.message, () => draw(key))); }
  }
  function select(key, silent) {
    value = key;
    items.forEach((t, i) => { heads[i].setAttribute('aria-selected', t.key === key); heads[i].tabIndex = t.key === key ? 0 : -1; });
    requestAnimationFrame(() => heads.find(b => b.tabIndex === 0)?.scrollIntoView({ block: 'nearest', inline: 'nearest' })); // tabs overflow sideways on phones
    const fresh = !panels.has(key);
    if (fresh) { panels.set(key, h('div', { role: 'tabpanel', 'aria-labelledby': `${base}-${key}` })); box.append(panels.get(key)); }
    for (const [k, p] of panels) p.hidden = k !== key;
    if (fresh) draw(key);
    if (!silent) onchange?.(key);
  }
  function move(e) {
    const step = { ArrowLeft: 1, ArrowRight: -1 }[e.key];
    if (!step) return;
    const i = (items.findIndex(t => t.key === value) + step + items.length) % items.length;
    select(items[i].key); heads[i].focus(); e.preventDefault();
  }
  Object.defineProperty(el, 'value', { get: () => value, set: k => select(k) });
  el.refresh = (key = value) => panels.has(key) ? draw(key) : undefined;
  if (items.length) select(value, true);
  return el;
}

// ---------- keyboard ----------
const visibleInputs = box => [...box.querySelectorAll('input,select,textarea')].filter(i => !i.disabled && !i.readOnly && i.tabIndex >= 0 && i.type !== 'file' && i.checkVisibility());
/** Enter moves to the next input inside `box`; on the last one it calls onlast. form() already does this. */
export function enterNext(box, onlast) {
  box.addEventListener('keydown', e => {
    if (e.key !== 'Enter' || e.defaultPrevented || e.isComposing || !e.target.matches('input,select')) return;
    e.preventDefault(); e.stopPropagation();
    const all = visibleInputs(box), next = all[all.indexOf(e.target) + 1];
    if (next) { next.focus(); next.select?.(); } else onlast?.();
  });
}

// Physical key → character, for a scanner typing while Windows is on the Persian keyboard layout.
const SYMBOLS = { Minus: '-', Slash: '/', Period: '.', Space: ' ', NumpadSubtract: '-', NumpadDecimal: '.', NumpadDivide: '/', NumpadAdd: '+' };
const keyChar = e => {
  if (/^[\x20-\x7e]$/.test(e.key)) return e.key;
  const m = /^(Key|Digit|Numpad)(.)$/.exec(e.code);
  return m ? (m[1] === 'Key' && !e.shiftKey ? m[2].toLowerCase() : m[2]) : SYMBOLS[e.code] ?? norm(e.key);
};
/** How fast a scanner types, in ms per key: average and longest pause. Speed alone tells it from a person. */
export const scanLimits = () => state.settings.scan_slow === '1' ? { average: 80, pause: 200 } : { average: 45, pause: 90 };
/** Calls handler(code) when a barcode scanner types a code and Enter or Tab. Whatever the scanner typed into a focused field is taken out again.
 *  Ignored while another modal is open above, and in inputs with a data-noscan attribute. Returns an unsubscribe function. */
export function onScan(handler) {
  const scope = topDialog();
  let text = '', last = 0, first = 0, target, before;
  const listener = e => {
    if (e.key === 'Shift' || e.isComposing) return;
    const gap = e.timeStamp - last;
    if (e.key === 'Enter' || e.key === 'Tab') {
      const code = text, typed = target, limits = scanLimits();
      text = '';
      if (code.length < 4 || gap > limits.pause || (e.timeStamp - first) / code.length > limits.average || topDialog() !== scope || typed?.closest?.('[data-noscan]')) return;
      e.preventDefault(); e.stopImmediatePropagation();
      if (before !== undefined && typed.isConnected) { rawValue(typed, before); typed.dispatchEvent(new Event('input', { bubbles: true })); }
      if (typed.getAttribute?.('role') === 'combobox') { typed.blur(); typed.focus(); } // drops the picker search the scan started
      handler(code.trim());
      return;
    }
    if (e.key.length !== 1 || e.ctrlKey || e.altKey || e.metaKey || e.repeat) { text = ''; return; }
    if (!text || gap > scanLimits().pause) {
      text = ''; first = e.timeStamp; target = e.target;
      before = target.matches?.('input,textarea') ? rawValue(target) : undefined;
    }
    text += keyChar(e);
    last = e.timeStamp;
  };
  document.addEventListener('keydown', listener, true);
  return () => document.removeEventListener('keydown', listener, true);
}

/** The text really shown in an input; money and date inputs replace .value with the wire value. */
export function rawValue(el, text) {
  const d = Object.getOwnPropertyDescriptor(el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype, 'value');
  return text === undefined ? d.get.call(el) : d.set.call(el, text);
}
