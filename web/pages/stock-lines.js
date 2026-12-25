// Shared by the stock pages: labels, document links, the grid of goods and the printed document.
import { h, api, fmt, can, button, badge, picker, qtyInput, moneyInput, textInput, textArea, dateInput, select, modal, toast, onScan, enterNext, searchProducts, printHTML, printHeader, plainTable, norm, moneyUnit } from '../ui.js';

export const KINDS = {
  opening: 'موجودی اولیه', purchase: 'خرید', purchase_return: 'برگشت از خرید', sale: 'فروش', sale_return: 'برگشت از فروش', transfer_in: 'ورود از انبار دیگر', transfer_out: 'خروج به انبار دیگر',
  receipt: 'رسید انبار', issue: 'خروج از انبار', waste: 'ضایعات', count: 'انبارگردانی', adjust: 'اصلاح موجودی', revise: 'اصلاح سند ورود', revalue: 'اصلاح ارزش',
};
export const STATUS = { posted: ['ثبت‌شده', 'ok'], void: ['باطل‌شده', 'bad'], open: ['باز', 'info'] };

const PERMISSION = { sales: 'sales.view', 'sales-returns': 'sales.return', purchases: 'purchases.view', 'purchase-returns': 'purchases.return', 'stock-docs': 'stock.docs', transfers: 'stock.docs', 'stock-count': 'stock.count' };
/** Title and number of the document behind a movement; a link when the user may open it. */
export function docLink(r) {
  const text = [r.doc_title, r.doc_number].filter(Boolean).join(' ');
  return r.doc_link && can(PERMISSION[r.doc_link.split('/')[1]]) ? h('a', { href: r.doc_link }, text) : text;
}
export const productLink = r => h('a', { href: `#/stock?tab=kardex&product_id=${r.product_id}` }, r.name);
export const kv = pairs => h('dl', { class: 'kv' }, pairs.filter(([, v]) => v !== null && v !== undefined && v !== '' && v !== false).map(([k, v]) => [h('dt', k), h('dd', v)]));

/** Hand-made read-only table. columns as in plainTable plus render(row). */
export const goodsTable = (columns, rows, foot) => {
  const node = plainTable(columns, rows.map(r => columns.map(c => r[c.key])), foot);
  node.className = 'data';
  [...node.tBodies[0].rows].forEach((tr, i) => columns.forEach((c, k) => { if (c.render) tr.cells[k].replaceChildren(c.render(rows[i]) ?? ''); }));
  return h('div', { class: 'table-wrap' }, node);
};

/** Product found by a scanned code: {product, factor} with factor in thousandths of the base unit, or null. */
export async function scanProduct(code, params) {
  const found = (await searchProducts(code, params)).find(r => r.exact);
  if (!found) return null;
  return { product: found, factor: found.units?.find(u => u.unit_id === found.scanned_unit_id)?.factor ?? 1000 };
}

const lineText = list => list.join('، ');
/** Asks for serial numbers. inbound: they are typed or scanned; otherwise chosen from `available`. Resolves to a list or null. */
export function askSerials({ name, inbound, value = [], available = [], count }) {
  return new Promise(resolve => {
    let answer = null;
    const known = new Set([...available, ...value]);
    const box = textArea({ rows: 8, dir: 'ltr', 'data-noscan': true, 'aria-label': 'شماره‌های سریال', placeholder: 'هر سریال در یک خط', value: value.join('\n') });
    const read = () => [...new Set(norm(box.value.replace(/[\n،,;]+/g, '|')).toUpperCase().split('|').map(s => s.trim()).filter(Boolean))];
    const tally = h('strong');
    const draw = () => {
      const n = read();
      tally.textContent = `${fmt.num(n.length)} سریال${count ? ` از ${fmt.num(count)}` : ''}`;
      for (const b of chips.children) b.setAttribute('aria-pressed', n.includes(b.textContent)), b.classList.toggle('primary', n.includes(b.textContent));
    };
    const chips = h('div', { class: 'toolbar' }, inbound ? null : [...known].map(s => button(s, { class: 'ltr', onclick: () => { const n = read(); box.value = (n.includes(s) ? n.filter(x => x !== s) : [...n, s]).join('\n'); draw(); } })));
    box.addEventListener('input', draw);
    modal({
      title: `سریال‌های «${name}»`, width: 480, onclose: () => resolve(answer),
      body: [h('p', { class: 'hint' }, inbound ? 'سریال‌ها را اسکن کنید یا بنویسید؛ هر کدام در یک خط.' : 'سریال‌ها را اسکن کنید یا از فهرست موجودی انتخاب کنید.'), box, tally,
        !inbound && (known.size ? h('div', { style: { maxHeight: '180px', overflow: 'auto' } }, chips) : h('p', { class: 'muted' }, 'سریالی از این کالا در این انبار موجود نیست.'))],
      actions: [{ label: 'تأیید', primary: true, run: close => {
        const list = read(), wrong = inbound ? [] : list.filter(s => !known.has(s));
        if (wrong.length) throw Object.assign(new Error(`این سریال‌ها در این انبار نیستند: ${lineText(wrong)}`), { user: true });
        if (count && list.length !== count) throw Object.assign(new Error(`باید ${count} سریال وارد شود.`), { user: true });
        answer = list; close();
      } }, { label: 'انصراف' }],
    });
    draw(); box.focus();
  });
}

/** onScan of the kit that also keeps a focused picker closed: the scan ran through it and would open its list. */
export const pageScan = handler => onScan(code => {
  const a = document.activeElement;
  if (a?.getAttribute('role') === 'combobox') { a.blur(); a.focus(); }
  return handler(code);
});

/**
 * Grid of goods with a product box and barcode scanning. o:
 *  mode      'in' (goods enter: cost, batch, expiry), 'out' (goods leave: choice of batch), 'adjust' (either, per line), 'plain' (quantity only), 'lend' (quantity only, with the stock that is not lent out yet)
 *  warehouse () => id of the warehouse, may be null
 *  items     stored lines, or [{product_id, qty, lot_no}] to start from
 * Element: .items() what the server wants, .validate() (shows the first problem), .refresh() after the warehouse changed, .stop() on leaving, .ready.
 */
export function goodsGrid({ mode, warehouse, items = [] }) {
  const lines = [], plain = mode === 'plain' || mode === 'lend', stocked = mode !== 'plain', costs = (mode === 'in' || mode === 'adjust') && can('products.cost');
  const narrow = matchMedia('(max-width: 560px)').matches; // a phone shows stock and direction under the name, so the quantity stays on screen
  const inbound = l => mode === 'in' || mode === 'adjust' && l.sign > 0;
  const total = h('td', { class: 'n' }), totalQty = h('td', { class: 'n' }), empty = h('p', { class: 'empty' }, 'هنوز کالایی اضافه نشده است. نام یا کد کالا را بنویسید، یا بارکد را اسکن کنید.');
  const stockLabel = mode === 'lend' ? 'در دسترس' : 'موجودی انبار';
  const heads = ['#', 'کالا', stocked && !narrow ? stockLabel : null, mode === 'adjust' && !narrow ? 'نوع' : null, 'تعداد', costs ? `بهای واحد (${moneyUnit()})` : null, costs ? 'ارزش' : null, ''].filter(x => x !== null);
  const at = heads.indexOf('تعداد');
  const foot = h('tr', heads.map((_, i) => i === 1 ? h('td', 'جمع') : i === at ? totalQty : costs && i === at + 2 ? total : h('td')));
  const table = h('table', { class: 'lines' }, h('thead', h('tr', heads.map((t, i) => h('th', { scope: 'col', class: i === at || costs && (i === at + 1 || i === at + 2) ? 'n' : null }, t || h('span', { class: 'sr-only' }, 'کارها'))))), h('tfoot', foot));
  const wrap = h('div', { class: 'table-wrap', style: { maxHeight: 'none' } }, table);
  const search = picker({ placeholder: 'نام، کد یا بارکد کالا…', 'aria-label': 'افزودن کالا', clearOnPick: true, search: q => searchProducts(q, { warehouse_id: warehouse() }).then(list => list.filter(p => !p.is_service)), onpick: p => p && add(p.id).catch(report) });
  const el = h('div', { class: 'stack' }, h('div', { style: { maxWidth: '520px' } }, search), wrap, empty);
  const report = e => { if (!e.status) console.error(e); toast(e.message, 'error'); };
  const loadInfo = id => api.get(`/api/stock/products/${id}`, { warehouse_id: warehouse() });

  function sums() {
    lines.forEach((l, i) => { l.box.rows[0].cells[0].textContent = i + 1; });
    wrap.hidden = !lines.length; empty.hidden = !!lines.length;
    totalQty.textContent = fmt.qty(lines.reduce((s, l) => s + (l.sign ?? 1) * l.base(), 0));
    if (costs) total.textContent = fmt.money(lines.reduce((s, l) => s + (inbound(l) ? Math.round((l.cost ?? 0) * l.base() / 1000) : 0), 0));
  }
  function drawLine(l) {
    const p = l.info, qty = qtyInput({ value: l.qty, 'aria-label': `تعداد ${p.name}`, disabled: !!p.track_serial && !plain, style: { width: narrow ? '76px' : '110px' } });
    const value = h('td', { class: 'n' }), unit = p.units.length > 1 ? select(p.units.map(u => ({ value: u.factor, label: u.name })), { value: l.factor, 'aria-label': 'واحد', style: { width: '96px', minWidth: '80px' }, onchange: e => { l.factor = e.target.value; show(); } }) : h('span', { class: 'muted' }, p.unit_name);
    const stock = h(narrow ? 'span' : 'td', { class: narrow ? '' : 'n' });
    const direction = mode === 'adjust' ? select([{ value: 1, label: 'اضافه' }, { value: -1, label: 'کسری' }], { value: l.sign, 'aria-label': 'نوع اصلاح', style: { width: '100px' }, onchange: e => { l.sign = e.target.value; l.lot_no = ''; l.serials = []; if (p.track_serial) l.qty = 0; redraw(l); } }) : null;
    const show = () => {
      if (stocked) {
        const have = p.qty + (l.was ?? 0) - (mode === 'lend' ? p.consigned_out : 0), short = !inbound(l) && l.base() > have;
        stock.replaceChildren(fmt.qty(have)); stock.classList.toggle('neg', short);
        short ? qty.setAttribute('aria-invalid', 'true') : qty.removeAttribute('aria-invalid');
      }
      value.textContent = inbound(l) ? fmt.money(Math.round((l.cost ?? 0) * l.base() / 1000)) : '';
      sums();
    };
    qty.addEventListener('input', () => { l.qty = qty.value; show(); });
    const cost = inbound(l) ? moneyInput({ value: l.cost, 'aria-label': 'بهای واحد', style: { width: '130px' } }) : null;
    cost?.addEventListener('input', () => { l.cost = cost.value; show(); });
    const text = (key, label) => textInput({ value: l[key], placeholder: label, 'aria-label': label, 'data-noscan': true, style: { width: '150px' }, onchange: e => { l[key] = e.target.value.trim(); } });
    const date = (key, label) => { const d = dateInput({ value: l[key], placeholder: label, 'aria-label': label }); d.style.width = '150px'; d.addEventListener('change', () => { l[key] = d.value ?? ''; }); return d; };
    const serials = p.track_serial && !plain ? button(`سریال‌ها (${fmt.num(l.serials.length)})`, { icon: 'barcode', class: l.serials.length ? '' : 'danger', onclick: async () => {
      const got = await askSerials({ name: p.name, inbound: inbound(l), value: l.serials, available: inbound(l) ? [] : p.serials.map(s => s.serial) });
      if (got) { l.serials = got; l.qty = got.length * 1000; l.factor = 1000; redraw(l); }
    } }) : null;
    const lots = p.lots.filter(x => x.lot_no);
    if (l.lot_no && !lots.some(x => x.lot_no === l.lot_no)) lots.push({ lot_no: l.lot_no, qty: 0 });
    const details = inbound(l)
      ? [text('lot_no', 'سری ساخت'), date('mfg_date', 'تاریخ تولید'), date('expiry_date', p.track_expiry ? 'تاریخ انقضا (لازم)' : 'تاریخ انقضا')]
      : lots.length ? select(lots.map(x => ({ value: x.lot_no, label: `${x.lot_no}${x.expiry_date ? ` · ${fmt.date(x.expiry_date)}` : ''} (${fmt.qty(x.qty)})` })), { value: l.lot_no || null, placeholder: 'سری ساخت: خودکار', 'aria-label': 'سری ساخت', style: { width: '280px' }, onchange: e => { l.lot_no = e.target.value ?? ''; } }) : null;
    // Batch, dates and serials sit in a second row: always for goods that need them, otherwise on request.
    const more = !plain && (serials || details) && h('tr', { class: 'line-more', hidden: !(serials || p.track_expiry || l.lot_no || l.expiry_date || l.mfg_date || !inbound(l)) }, h('td'), h('td', { colspan: heads.length - 1 }, h('div', { class: 'toolbar' }, serials, details)));
    const box = h('tbody', h('tr', h('td', { class: 'muted' }), h('td', { style: { minWidth: narrow ? '100px' : '170px' } }, h('div', p.name), h('small', { class: 'muted' }, h('span', { class: 'ltr' }, p.code), p.track_serial ? ' · سریالی' : ''), narrow && stocked && h('small', { class: 'muted', style: { display: 'block' } }, `${stockLabel}: `, stock), narrow && direction),
      stocked && !narrow ? stock : null,
      direction && !narrow ? h('td', direction) : null,
      h('td', h('div', { class: 'toolbar', style: { flexWrap: 'nowrap', justifyContent: 'end' } }, qty, unit)),
      costs ? h('td', { class: 'n' }, cost) : null, costs ? value : null,
      h('td', { class: 'row-actions', style: { textAlign: 'end' } }, more?.hidden && button('', { icon: 'tag', ghost: true, title: 'سری ساخت و تاریخ انقضا', onclick: () => { more.hidden = !more.hidden; if (!more.hidden) more.querySelector('input').focus(); } }),
        button('', { icon: 'trash', ghost: true, danger: true, title: `حذف ${p.name}`, onclick: () => { lines.splice(lines.indexOf(l), 1); l.box.remove(); sums(); search.focus(); } }))), more);
    if (more && !more.hidden) for (const td of box.rows[0].cells) td.style.borderBlockEnd = '0';
    enterNext(box, () => search.focus());
    l.box = box; l.qtyInput = qty; l.serialButton = serials; l.show = () => { qty.value = l.qty; show(); };
    return show;
  }
  function redraw(l) {
    const old = l.box, show = drawLine(l);
    old ? old.replaceWith(l.box) : table.tFoot.before(l.box);
    show();
  }
  /** from: a stored line or {qty, lot_no}. */
  async function insert(id, from = {}) {
    const info = await loadInfo(id), qty = from.qty ?? null;
    const l = { id: from.id, info, sign: mode === 'adjust' && qty < 0 ? -1 : 1, qty: qty === null ? null : Math.abs(qty), factor: from.factor ?? 1000, cost: from.unit_cost ?? info.unit_cost ?? null,
      lot_no: from.lot_no ?? '', mfg_date: from.mfg_date ?? '', expiry_date: from.expiry_date ?? '', serials: from.serials ?? [], note: from.note ?? '' };
    l.base = () => Math.round((l.qty ?? 0) * l.factor / 1000);
    if (from.id) { // goods of this document count as available again while it is edited
      if (!inbound(l)) l.was = l.base();
      if (!inbound(l)) for (const s of l.serials) if (!info.serials.some(x => x.serial === s)) info.serials.push({ serial: s });
    }
    if (info.track_serial && !plain && !from.id) l.qty = l.serials.length * 1000;
    lines.push(l); redraw(l);
    return l;
  }
  const same = (id, factor) => lines.find(l => l.info.product_id === id && (!factor || l.factor === factor));
  async function add(id) {
    const old = same(id);
    const l = old ?? await insert(id);
    if (l.info.track_serial && !plain) l.serialButton.focus();
    else { l.qtyInput.focus(); l.qtyInput.select(); }
  }
  async function scan(code) {
    const hit = await scanProduct(code, { warehouse_id: warehouse() });
    if (!hit) {
      const s = plain || mode === 'in' ? null : (await api.get('/api/stock/serials', { q: code })).rows.find(r => r.serial === norm(code).toUpperCase() && r.status === 'in_stock');
      if (!s) return toast(`کالایی با بارکد ${code} پیدا نشد.`, 'error');
      const l = same(s.product_id) ?? await insert(s.product_id);
      if (!l.serials.includes(s.serial)) l.serials.push(s.serial);
      l.qty = l.serials.length * 1000;
      return redraw(l);
    }
    if (hit.product.is_service) return toast(`«${hit.product.name}» خدمات است و موجودی ندارد.`, 'error');
    const l = same(hit.product.id, hit.factor) ?? await insert(hit.product.id, { factor: hit.factor });
    if (l.info.track_serial && !plain) { l.serialButton.focus(); return toast(`سریال‌های «${l.info.name}» را وارد کنید.`, 'info'); }
    l.qty = (l.qty ?? 0) + 1000; l.show();
    l.box.scrollIntoView({ block: 'nearest' });
  }
  let queue = Promise.resolve();
  el.stop = pageScan(code => {
    queue = queue.then(() => scan(code)).catch(report);
  });
  el.refresh = async () => { for (const l of lines) { const was = l.info; l.info = await loadInfo(was.product_id); if (inbound(l) === false) l.was = 0; redraw(l); } };
  el.items = () => lines.map(l => ({ id: l.id, product_id: l.info.product_id, qty: l.sign * l.base(), unit_cost: inbound(l) && costs ? l.cost ?? 0 : undefined, lot_no: l.lot_no, mfg_date: inbound(l) ? l.mfg_date : '', expiry_date: inbound(l) ? l.expiry_date : '', serials: l.serials, note: l.note }));
  el.validate = () => {
    const bad = (text, node) => { toast(text, 'error'); node?.focus(); return false; };
    if (!lines.length) return bad('دست‌کم یک کالا اضافه کنید.', search);
    for (const l of lines) {
      if (l.info.track_serial && !plain && !l.serials.length) return bad(`سریال‌های «${l.info.name}» را وارد کنید.`, l.serialButton);
      if (l.base() <= 0) return bad(`تعداد «${l.info.name}» را وارد کنید.`, l.qtyInput);
      if (inbound(l) && l.info.track_expiry && !l.expiry_date) return bad(`تاریخ انقضای «${l.info.name}» را وارد کنید.`, l.box.querySelectorAll('.date-input input')[1]);
    }
    return true;
  };
  el.focus = () => search.focus();
  sums();
  el.ready = (async () => { for (const i of items) await insert(i.product_id, i); })();
  return el;
}

/** Prints a stock document. info: [[label, text]], signs: titles above the signature lines. */
export const printDocument = ({ title, info, columns, rows, foot, note, signs = [] }) => printHTML({
  title, body: h('div', printHeader(), h('h1', title), h('div', { class: 'doc-info' }, info.filter(([, v]) => v).map(([k, v]) => h('div', `${k}: `, h('strong', v)))),
    columns.some(c => c.type === 'money') && h('p', { class: 'print-note' }, `مبالغ به ${moneyUnit()}`), plainTable(columns, rows, foot), note && h('p', `توضیح: ${note}`), h('div', { class: 'signs' }, signs.map(s => h('div', s)))),
  css: '.doc-info{display:grid;grid-template-columns:1fr 1fr;gap:2px 24px;margin-block-end:8px}.signs{display:flex;justify-content:space-around;margin-block-start:28px;padding-block-end:48px}.thermal .doc-info{grid-template-columns:1fr}.thermal .signs{gap:8px}',
});

/** Serial, batch and expiry of a line as one text. */
export const lineDetails = r => [r.lot_no && `سری ${r.lot_no}`, r.mfg_date && `تولید ${fmt.date(r.mfg_date)}`, r.expiry_date && `انقضا ${fmt.date(r.expiry_date)}`, r.serials?.length && `سریال: ${lineText(r.serials)}`].filter(Boolean).join(' · ');
export const statusBadge = s => badge(...(STATUS[s] ?? [s]));

/** Reads ?items=[{product_id,qty,…}] of a link. */
export function queryItems(query) {
  try { return JSON.parse(query.items ?? '[]').filter(i => Number.isInteger(i.product_id)); } catch { return []; }
}
