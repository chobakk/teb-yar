// dataTable.
import { can, fmt, norm, moneyUnit } from './format.js';
import { h, icon, button, badge, menu, emptyState, errorPanel, busy } from './dom.js';
import { exportCSV, exportXLSX, printHTML, letterhead, printHeader, plainTable } from './print.js';

const NUMBERS = ['money', 'qty', 'percent', 'num'];
export const cellText = (v, type) => ({ money: fmt.money, qty: fmt.qty, percent: fmt.percent, num: fmt.num, date: fmt.date, datetime: fmt.dateTime })[type]?.(v) ?? String(v ?? '');

/** o.columns: [{key, label, type:'text|money|qty|date|datetime|percent|num|badge|node', render(row) → node|text, width, sum, sortable,
 *    tones:{value:[label, tone]} for badge, exportValue(row)}].
 *  o.rows, or o.load(params) → {rows, total, sums} or a plain array. params = {page (from 1), limit, offset, sort, dir:'asc'|'desc'}; sums = {key: number} over
 *    all matching rows. Sorting happens here when every row is loaded; otherwise only columns with sortable:true sort, through load.
 *  o.pageSize (50), onrow(row), empty (text or node), title, exportName, toolbar:[nodes], rowClass(row), landscape (print).
 *  o.actions: [{label, icon, danger, show(row), run(row)}]; the first three are buttons, the rest go in a menu.
 *  Export and print appear when title or exportName is given; Excel and CSV need the permission export.use.
 *  Element: .reload({keepPage}) (goes to page 1 unless keepPage), .setRows(rows), .rows (loaded rows), .values of the last load in .result. */
export function dataTable({ columns, rows = [], load, pageSize = 50, onrow, actions = [], empty = 'موردی برای نمایش نیست.', title, exportName, toolbar: tools = [], rowClass, landscape }) {
  columns = columns.filter(Boolean);
  actions = actions.filter(Boolean);
  let all = rows, total = rows.length, sums = null, page = 0, sort = null, dir = 1, seq = 0;
  const complete = () => !load || total <= all.length;
  const hasMoney = columns.some(c => c.type === 'money');
  const count = h('span', { class: 'table-count' });
  const name = exportName ?? title;
  const exportBtn = name && button('خروجی', { icon: 'download', ghost: true, 'aria-haspopup': 'menu', onclick: () => menu(exportBtn, [
    can('export.use') && { label: 'فایل اکسل', icon: 'excel', run: () => busy(exportBtn, async () => exportXLSX(name, columns.filter(exportable), await dump())) },
    can('export.use') && { label: 'فایل CSV', icon: 'file', run: () => busy(exportBtn, async () => exportCSV(name, columns.filter(exportable), await dump())) },
    { label: 'چاپ', icon: 'print', run: () => busy(exportBtn, print) },
  ]) });
  const head = h('div', { class: 'table-head' }, title && h('h2', title), h('div', { class: 'toolbar' }, tools), h('div', { class: 'table-tools' }, count, exportBtn));
  const thead = h('thead'), tbody = h('tbody'), tfoot = h('tfoot'), pager = h('nav', { class: 'pager', 'aria-label': 'صفحه‌ها' });
  const wrap = h('div', { class: 'table-wrap', tabindex: 0, role: 'region', 'aria-label': title ?? 'جدول' }, h('table', { class: 'data' }, thead, tbody, tfoot)), state = h('div', { class: 'table-state' });
  const el = h('div', { class: 'table' }, head, wrap, state, pager);
  if (!title && !tools.length && !name) head.hidden = true;

  const exportable = c => c.label && (c.type !== 'node' || c.exportValue);
  const compare = (a, b) => typeof a === 'number' && typeof b === 'number' ? a - b : norm(a).localeCompare(norm(b), 'fa', { numeric: true });
  const sorted = list => {
    if (!sort || !complete()) return list;
    const c = columns.find(x => x.key === sort), val = r => c.type === 'node' && r[sort] === undefined ? c.exportValue?.(r) : r[sort];
    return [...list].sort((a, b) => { const x = val(a) ?? null, y = val(b) ?? null; return x === null || y === null ? (x === null) - (y === null) : compare(x, y) * dir; });
  };
  const totalOf = (c, list = all) => sums?.[c.key] ?? (complete() ? list.reduce((s, r) => s + (Number(r[c.key]) || 0), 0) : null);

  function cell(c, r) {
    const v = r[c.key];
    let out = c.render ? c.render(r) : c.type === 'badge' ? (c.tones?.[v] ?? v) : cellText(v, c.type);
    if (c.type === 'badge' && out !== null && out !== undefined && out !== '' && !(out instanceof Node)) out = Array.isArray(out) ? badge(...out) : badge(out);
    const number = NUMBERS.includes(c.type);
    return h('td', { class: [number || c.type === 'date' || c.type === 'datetime' ? 'n' : '', number && v < 0 ? 'neg' : '', typeof out === 'string' && !/\s/.test(out) ? 'nowrap' : ''].join(' ').trim() || null }, out);
  }
  function actionCell(r) {
    const list = actions.filter(a => !a.show || a.show(r)), shown = list.length > 4 ? 3 : 4;
    const box = h('td', { class: 'row-actions' }, list.slice(0, shown).map(a => {
      const b = a.icon ? button('', { icon: a.icon, ghost: true, title: a.label, danger: a.danger }) : button(a.label, { ghost: true, danger: a.danger });
      b.addEventListener('click', () => busy(b, () => a.run(r)));
      return b;
    }));
    if (list.length > shown) {
      const more = button('', { icon: 'more', ghost: true, title: 'کارهای بیشتر', 'aria-haspopup': 'menu', onclick: () => menu(more, list.slice(shown).map(a => ({ ...a, run: () => a.run(r) }))) });
      box.append(more);
    }
    return box;
  }
  function drawHead() {
    thead.replaceChildren(h('tr', columns.map(c => {
      const can = c.key && c.label && c.sortable !== false && (complete() ? c.type !== 'node' || c.exportValue : c.sortable), on = sort === c.key;
      return h('th', { scope: 'col', style: c.width ? { width: typeof c.width === 'number' ? `${c.width}px` : c.width } : null, class: NUMBERS.includes(c.type) ? 'n' : null, 'aria-sort': on ? (dir > 0 ? 'ascending' : 'descending') : null },
        can ? h('button', { type: 'button', onclick: () => sortBy(c.key) }, c.label, icon(on ? (dir > 0 ? 'chevron-up' : 'chevron-down') : 'sort', 12)) : c.label);
    }), actions.length ? h('th', { class: 'row-actions' }, h('span', { class: 'sr-only' }, 'کارها')) : null));
  }
  function draw() {
    drawHead();
    const pages = Math.max(1, Math.ceil(total / pageSize));
    const view = load && !(complete() && all.length > pageSize) ? sorted(all) : sorted(all).slice(page * pageSize, (page + 1) * pageSize);
    tbody.replaceChildren(...view.map(r => {
      const tr = h('tr', { class: rowClass?.(r) || null }, columns.map(c => cell(c, r)), actions.length ? actionCell(r) : null);
      if (onrow) {
        tr.tabIndex = 0; tr.classList.add('clickable');
        tr.addEventListener('click', e => { if (!e.target.closest('a,button,input,select,label,textarea') && !String(getSelection())) onrow(r); });
        tr.addEventListener('keydown', e => { if (e.key === 'Enter' && e.target === tr) { e.preventDefault(); onrow(r); } });
      }
      return tr;
    }));
    const summed = columns.some(c => c.sum) && all.length > 0 && columns.some(c => c.sum && totalOf(c) !== null);
    tfoot.replaceChildren(...(summed ? [h('tr', columns.map((c, i) => c.sum ? h('td', { class: `n ${totalOf(c) < 0 ? 'neg' : ''}` }, cellText(totalOf(c), c.type)) : h('td', { class: 'nowrap' }, i === 0 ? 'جمع کل' : '')), actions.length ? h('td') : null)] : []));
    wrap.hidden = !all.length;
    state.replaceChildren(...(all.length ? [] : [empty instanceof Node ? empty : emptyState(empty)]));
    count.textContent = total ? `${fmt.num(total)} مورد${hasMoney ? ` · مبالغ به ${moneyUnit()}` : ''}` : '';
    const step = (label, name, to) => button('', { icon: name, ghost: true, title: label, disabled: to < 0 || to >= pages || to === page, onclick: () => turn(to) });
    pager.hidden = pages < 2;
    pager.replaceChildren(step('صفحه اول', 'chevron-right', 0), button('قبلی', { ghost: true, disabled: page === 0, onclick: () => turn(page - 1) }), h('span', `صفحه ${fmt.num(page + 1)} از ${fmt.num(pages)}`),
      button('بعدی', { ghost: true, disabled: page >= pages - 1, onclick: () => turn(page + 1) }), step('صفحه آخر', 'chevron-left', pages - 1));
  }
  const turn = to => { page = to; wrap.scrollTop = 0; return complete() ? draw() : fetchRows(); };
  function sortBy(key) {
    if (sort !== key) { sort = key; dir = 1; } else if (dir === 1) dir = -1; else { sort = null; dir = 1; }
    const at = columns.findIndex(c => c.key === key);
    page = 0;
    Promise.resolve(complete() ? draw() : fetchRows()).then(() => thead.rows[0].cells[at]?.querySelector('button')?.focus());
  }
  const params = (offset, limit) => ({ page: Math.floor(offset / limit) + 1, limit, offset, ...(sort ? { sort, dir: dir > 0 ? 'asc' : 'desc' } : {}) });
  const unpack = r => Array.isArray(r) ? { rows: r } : r ?? {};
  async function fetchRows() {
    const me = ++seq;
    el.setAttribute('aria-busy', 'true');
    try {
      const r = unpack(await load(params(page * pageSize, pageSize)));
      if (me !== seq) return;
      all = r.rows ?? []; total = r.total ?? (page * pageSize + all.length); sums = r.sums ?? null;
      el.result = r;
      if (!all.length && page > 0) { page = 0; return await fetchRows(); }
      draw();
    } catch (e) {
      if (me !== seq) return;
      console.error(e);
      all = []; wrap.hidden = true; pager.hidden = true; count.textContent = '';
      state.replaceChildren(errorPanel(e.message, fetchRows));
    } finally { if (me === seq) el.removeAttribute('aria-busy'); }
  }
  async function allRows() {
    if (complete()) return sorted(all);
    const out = [];
    while (out.length < total) {
      const got = unpack(await load(params(out.length, 5000))).rows ?? [];
      if (!got.length) break;
      out.push(...got);
    }
    return out;
  }
  // Raw wire values where there are any; otherwise what the cell shows.
  const shown = (c, r) => cell(c, r).textContent.replaceAll('\u200e', '');
  const value = (c, r) => {
    if (c.exportValue) return c.exportValue(r);
    if (c.type === 'badge') return shown(c, r);
    if (c.type && c.type !== 'text' && r[c.key] !== undefined) return r[c.key];
    return c.render ? shown(c, r) : r[c.key] ?? '';
  };
  const dump = async () => { const cols = columns.filter(exportable); return (await allRows()).map(r => cols.map(c => value(c, r))); };
  async function print() {
    const cols = columns.filter(exportable), data = await dump();
    const foot = cols.some(c => c.sum) ? cols.map((c, i) => c.sum ? totalOf(c) : i ? '' : 'جمع کل') : null;
    await printHTML({ title: name, paper: 'a4', landscape: landscape ?? cols.length > 7, body: h('div', printHeader(await letterhead()), h('h1', name), hasMoney && h('p', { class: 'print-note' }, `مبالغ به ${moneyUnit()}`), plainTable(cols, data, foot)) });
  }

  el.reload = ({ keepPage = false } = {}) => { if (!keepPage) page = 0; if (load) return fetchRows(); draw(); return Promise.resolve(); };
  el.setRows = list => { all = list ?? []; total = all.length; sums = null; page = Math.min(page, Math.max(0, Math.ceil(total / pageSize) - 1)); draw(); };
  Object.defineProperty(el, 'rows', { get: () => all });
  if (load) { drawHead(); state.replaceChildren(h('div', { class: 'loading' }, 'در حال بارگذاری…')); fetchRows(); } else draw();
  return el;
}
