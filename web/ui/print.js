// Printing, Excel/CSV export and barcodes.
import { state, fmt, jalali, csvText, code128, latin } from './format.js';
import { h, svg } from './dom.js';
import { api, saveBlob } from './api.js';
import { cellText } from './table.js';

/** A logo as an object URL, by default the one of the shop; the built-in logo when none is set. */
export const logoUrl = async (id = state.settings.logo_attachment_id) => {
  if (Number(id)) { try { return await api.blobUrl(`/api/attachments/${id}`); } catch { /* deleted logo: use the built-in one */ } }
  return new URL('/img/logo.jpg', location.href).href;
};
/** What papers show of the seller: a branch's own name, contacts, logo and footer; whatever it leaves empty is the shop's. Without a branch, the shop's. */
export async function letterhead(branchId) {
  const s = state.settings, b = branchId ? (await api.get('/api/lookups/letterheads')).find(x => x.id === branchId) : null;
  return { name: b?.shop_name || s.shop_name || 'طب یار', phone: b?.phone || s.shop_phone, address: b?.address || s.shop_address, code: b?.economic_code || s.shop_economic_code, logo: b?.logo_attachment_id || s.logo_attachment_id || '', footer: b?.print_footer || s.print_footer };
}
/** Logo, name and contact lines for the top of a printed page. shop: from letterhead(branch of the document). */
export function printHeader(shop) {
  const img = h('img', { alt: '', 'data-logo': shop.logo });
  logoUrl(shop.logo).then(u => { img.src = u; });
  return h('header', { class: 'print-header' }, img, h('div', h('strong', shop.name),
    h('div', [shop.phone && `تلفن: ${shop.phone}`, shop.code && `کد اقتصادی: ${shop.code}`].filter(Boolean).join('  |  ')),
    shop.address && h('div', shop.address)));
}

const COLUMN_NUMBER = ['money', 'qty', 'percent', 'num', 'date', 'datetime'];
/** Plain table node for printing. rows: arrays in column order; foot: one more such row. */
export const plainTable = (columns, rows, foot) => h('table', { class: 'print-table' },
  h('thead', h('tr', columns.map(c => h('th', c.label)))),
  h('tbody', rows.map(r => h('tr', columns.map((c, i) => h('td', { class: COLUMN_NUMBER.includes(c.type) ? 'n' : /^\S{1,20}$/.test(r[i]) ? 'nowrap' : null }, cellText(r[i], c.type)))))), // a code like K-1001 stays on one line
  foot && h('tfoot', h('tr', columns.map((c, i) => h('td', { class: COLUMN_NUMBER.includes(c.type) ? 'n' : null }, typeof foot[i] === 'string' ? foot[i] : cellText(foot[i], c.type))))));

const PAPER = {
  a4: { page: 'A4', margin: '12mm', room: [186, 273] }, a5: { page: 'A5', margin: '8mm', room: [132, 194] }, // room: mm between the margins, portrait and landscape
  thermal80: { roll: 80, margin: '2mm 4mm 0' }, thermal58: { roll: 58, margin: '2mm 3mm 0' }, label: { page: '50mm 30mm', margin: '0' },
};
/** Prints a node. paper: a4 a5 thermal80 thermal58 label. Extra: landscape (a4/a5), size (label size, e.g. '40mm 25mm'). In a label sheet give each label class "label".
 *  Resolves when the print window has closed. The page has style.css loaded, so the same classes work. */
export async function printHTML({ title = '', body, paper = state.settings.print_paper || 'a4', css = '', landscape = false, size }) {
  document.getElementById('print-frame')?.remove();
  const p = PAPER[paper] ?? PAPER.a4, frame = h('iframe', { id: 'print-frame', 'aria-hidden': 'true', tabindex: -1, style: { width: `${p.roll ?? p.room?.[+landscape] ?? 210}mm` } });
  document.body.append(frame);
  const doc = frame.contentDocument;
  doc.documentElement.lang = 'fa'; doc.documentElement.dir = 'rtl';
  doc.title = title;
  const sheet = h('link', { rel: 'stylesheet', href: new URL('/style.css', location.href).href });
  const loaded = new Promise(done => { sheet.onload = sheet.onerror = done; });
  const pageStyle = h('style');
  doc.head.append(doc.adoptNode(sheet), doc.adoptNode(pageStyle), doc.adoptNode(h('style', css)));
  doc.body.className = `print ${p.roll ? 'thermal' : paper}`;
  const rule = pageSize => { pageStyle.textContent = `@page{size:${pageSize};margin:${p.roll ? 0 : p.margin}} body.print{padding:${p.roll ? p.margin : 0}}`; };
  rule(p.roll ? `${p.roll}mm 200mm` : paper === 'label' ? size ?? p.page : `${p.page}${landscape ? ' landscape' : ''}`);
  doc.body.append(doc.importNode(body, true));
  for (const i of doc.querySelectorAll('img[data-logo]')) i.src = await logoUrl(i.dataset.logo);
  await loaded;
  await Promise.all([...doc.images].map(i => i.decode().catch(() => {})));
  await Promise.all(['400', '700'].map(w => doc.fonts.load(`${w} 12px Vazirmatn`)));
  // A table wider than the paper gets smaller letters instead of losing its last columns.
  for (const t of doc.querySelectorAll('table')) { const share = t.parentElement.clientWidth / t.offsetWidth; if (share < 1) t.style.zoom = share * 0.98; }
  // A receipt has no page breaks: the page is made exactly as long as its content.
  if (p.roll) rule(`${p.roll}mm ${Math.ceil(doc.body.getBoundingClientRect().height * 25.4 / 96) + 4}mm`);
  frame.contentWindow.focus();
  frame.contentWindow.print();
}

const asArrays = (columns, rows) => rows.map(r => Array.isArray(r) ? r : columns.map(c => r[c.key]));
const fileName = name => String(name).replace(/[\\/:*?"<>|]/g, ' ').trim() + ' ' + jalali.text(jalali.today()).replaceAll('/', '-');
/** columns: [{key,label,type}]; rows: arrays in column order, or objects read by key. Cells are wire values (rial, thousandths, ISO dates); the server formats them by type. */
export const exportXLSX = (name, columns, rows) => api.download('/api/export/xlsx', null, `${fileName(name)}.xlsx`,
  { body: { name, title: name, columns: columns.map(c => ({ label: c.label, type: ['node', 'badge'].includes(c.type) ? 'text' : c.type ?? 'text' })), rows: asArrays(columns, rows) } });
/** Same arguments as exportXLSX; money is written in the display currency, dates in Jalali. */
export async function exportCSV(name, columns, rows) {
  saveBlob(new Blob([csvText(columns, asArrays(columns, rows))], { type: 'text/csv;charset=utf-8' }), `${fileName(name)}.csv`);
}

/** Code 128 barcode (sets B and C). o: {height: bar height in px, module: width of the thinnest bar in px, text: false hides the digits}. */
export function barcodeSVG(value, { height = 48, module = 1.5, text = true } = {}) {
  const bars = code128(value), quiet = 10;
  const total = [...bars].reduce((s, c) => s + +c, 0) + quiet * 2, label = text ? 14 : 0;
  let x = quiet, d = '';
  [...bars].forEach((c, i) => { if (i % 2 === 0) d += `M${x} 0h${c}v${height}h-${c}z`; x += +c; });
  return svg('svg', { class: 'barcode', width: total * module, height: height + label, viewBox: `0 0 ${total * module} ${height + label}`, role: 'img', 'aria-label': `بارکد ${latin(value)}`, 'shape-rendering': 'crispEdges' },
    svg('path', { d, transform: `scale(${module} 1)` }),
    text && svg('text', { x: total * module / 2, y: height + 12, 'text-anchor': 'middle', 'font-size': 12, 'font-family': 'Arial, sans-serif', direction: 'ltr' }, latin(value)));
}
