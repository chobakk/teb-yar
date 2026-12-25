// مرکز گزارش‌ها. The list and every report come from the server's registry (internal/reports/registry.go); this page only draws them.
import { state, api, h, icon, fmt, norm, jalali, button, go, pageHead, textInput, filterBar, card, statTile, barChart, lineChart, dataTable, emptyState, errorPanel, can, lookup, searchCustomers } from '../ui.js';

const STYLE = `
.report-list li { display: flex; align-items: center; gap: 4px; border-block-end: 1px solid var(--line); } .report-list li:last-child { border: 0; } .report-list a { flex: 1; display: grid; padding-block: 7px; color: inherit; text-decoration: none; } .report-list a:hover strong { color: var(--primary); } .report-list strong { font-weight: 500; } .report-list small { color: var(--ink-2); font-size: 12.5px; }
.report-list .btn { color: var(--ink-2); } .report-list [aria-pressed=true] .icon { fill: #e0a100; stroke: #b7791f; } .report-search { max-width: 420px; margin-block-end: 16px; } .report-note { margin-block-end: 12px; } .report-body[aria-busy=true] { opacity: .6; } .report-body > * { margin-block-end: 16px; }
.report-page .req { display: none; }
.report-groups { columns: 3 300px; column-gap: 16px; } .report-groups .card { break-inside: avoid; margin-block-end: 16px; }`;

const favKey = () => `reports.fav.${state.user?.id}`;
const favourites = () => { try { return JSON.parse(localStorage.getItem(favKey())) ?? []; } catch { return []; } };

const options = list => list.map(([value, label]) => ({ value, label }));
const names = async (list, label = 'name') => (await lookup(list)).map(x => ({ value: x.key ?? x.id, label: x[label] }));
/** Filters a report may ask for. Each returns a filterBar field, or null when there is nothing to choose. */
const FILTERS = {
  by: () => ({ label: 'به تفکیک', type: 'select', required: true, value: 'month', options: options([['day', 'روز'], ['week', 'هفته'], ['month', 'ماه'], ['season', 'فصل'], ['year', 'سال']]) }),
  category_id: async () => ({ label: 'دسته کالا', type: 'select', options: [...await names('categories'), { value: 0, label: 'بدون دسته' }] }),
  customer_id: async () => can('customers.view') && ({ label: 'مشتری', type: 'picker', search: searchCustomers, placeholder: 'همه' }),
  supplier_id: async () => ({ label: 'تأمین‌کننده', type: 'select', options: await names('suppliers') }),
  seller_id: async () => ({ label: 'فروشنده', type: 'select', options: await names('users') }),
  warehouse_id: async () => ({ label: 'انبار', type: 'select', options: await names('warehouses') }),
  method: async () => ({ label: 'روش پرداخت', type: 'select', options: await names('payment_methods') }),
  direction: () => ({ label: 'نوع چک', type: 'select', options: options([['in', 'دریافتی'], ['out', 'پرداختی']]) }),
  check_status: () => ({ label: 'وضعیت', type: 'select', options: options([['open', 'در جریان'], ['deposited', 'واگذار به بانک'], ['cleared', 'پاس شده'], ['bounced', 'برگشتی'], ['endorsed', 'خرج شده']]) }),
  installment_status: () => ({ label: 'وضعیت', type: 'select', options: options([['open', 'پرداخت‌نشده'], ['overdue', 'عقب‌افتاده'], ['paid', 'پرداخت‌شده']]) }),
  branch_id: async () => { const b = state.user?.branch_id ? [] : await names('branches'); return b.length > 1 && { label: 'شعبه', type: 'select', options: b }; },
};

export default {
  title: 'گزارش‌ها',
  async render(el, { id, query }) {
    const { reports } = await api.get('/api/reports');
    el.append(h('style', STYLE));
    return id ? view(el, id, query, reports) : centre(el, reports);
  },
};

function centre(el, reports) {
  if (can('reports.profit')) reports = [{ key: 'month-report', title: 'گزارش پایان ماه', hint: 'چقدر فروختید، چقدر هزینه شد و چقدر سود کردید', group: 'سود', href: '#/month-report' }, ...reports];
  const box = h('div'), search = textInput({ placeholder: 'جستجوی گزارش، مثلاً سود یا بدهکار', 'aria-label': 'جستجوی گزارش', type: 'search', oninput: draw });
  const link = r => {
    const on = favourites().includes(r.key), star = button('', { icon: 'star', ghost: true, title: on ? 'برداشتن از برگزیده‌ها' : 'افزودن به برگزیده‌ها', 'aria-pressed': on, onclick: () => {
      const f = favourites();
      localStorage.setItem(favKey(), JSON.stringify(on ? f.filter(k => k !== r.key) : [...f, r.key]));
      draw();
      box.querySelector(`[data-star="${r.key}"]`)?.focus();
    }, 'data-star': r.key });
    return h('li', h('a', { href: r.href ?? `#/reports/${r.key}` }, h('strong', r.title), h('small', r.hint)), star);
  };
  function draw() {
    const words = norm(search.value).split(' ').filter(Boolean), found = reports.filter(r => words.every(w => norm(`${r.title} ${r.hint} ${r.group}`).includes(w)));
    const fav = favourites(), groups = [...new Set(found.map(r => r.group))];
    const liked = found.filter(r => fav.includes(r.key));
    box.replaceChildren(found.length ? h('div', { class: 'report-groups' },
      liked.length ? card('برگزیده‌ها', h('ul', { class: 'report-list' }, liked.map(link))) : null,
      groups.map(g => card(g, h('ul', { class: 'report-list' }, found.filter(r => r.group === g).map(link))))) : emptyState('گزارشی با این نام پیدا نشد.', { label: 'نمایش همه گزارش‌ها', run: () => { search.value = ''; draw(); search.focus(); } }));
  }
  search.addEventListener('keydown', e => { if (e.key === 'Enter') box.querySelector('.report-list a')?.click(); });
  el.append(pageHead('گزارش‌ها', { sub: 'روی ستاره بزنید تا گزارش‌های پرکاربرد بالای صفحه بمانند.' }), h('div', { class: 'report-search' }, search), box);
  draw();
}

async function view(el, key, query, reports) {
  // Reports opened from a figure (entries, cash-docs) are not in the list; what they need is in the address.
  const meta = reports.find(r => r.key === key) ?? { key, title: 'ریز محاسبه', filters: [], dates: 'range', period: 'month' };
  const fields = [], own = new Set(['from', 'to', 'range']);
  if (meta.dates === 'range') fields.push({ name: 'dates', label: 'بازه زمانی', type: 'daterange', value: query.from || query.to ? { from: query.from ?? '', to: query.to ?? '' } : query.range ?? meta.period });
  if (meta.dates === 'to') fields.push({ name: 'to', label: 'در پایان روز', type: 'date', value: query.to ?? jalali.today() });
  for (const name of [...meta.filters, 'branch_id']) {
    const f = await FILTERS[name]?.();
    if (!f) continue;
    const value = query[name] === undefined ? f.value : f.type === 'picker' ? +query[name] : f.options.find(o => String(o.value) === query[name])?.value;
    fields.push({ ...f, name, value });
    own.add(name);
  }
  const rest = Object.fromEntries(Object.entries(query).filter(([k]) => !own.has(k)));
  const heading = pageHead(meta.title, { sub: meta.hint, actions: [button('همه گزارش‌ها', { icon: 'arrow-right', ghost: true, onclick: () => go('#/reports') })] });
  const body = h('div', { class: 'report-body' }), bar = fields.length ? filterBar(fields, load) : null;
  el.append(h('div', { class: 'report-page' }, heading, bar, body));
  let turn = 0;

  function params() {
    const { dates, ...v } = bar?.values() ?? {}, p = { ...rest, ...v };
    if (dates) Object.assign(p, { from: dates.from, to: dates.to });
    if (String(p.category_id) !== query.category_id) delete p.exact; // it belonged to the category the link came from
    return Object.fromEntries(Object.entries(p).filter(([, x]) => x !== null && x !== undefined && x !== ''));
  }
  async function load() {
    const me = ++turn, p = params(), preset = bar?.input('dates')?.preset;
    // Keep the choices in the address, so coming back from a document shows the same report.
    const shown = { ...p };
    if (preset && preset !== 'custom') { delete shown.from; delete shown.to; shown.range = preset; }
    history.replaceState(null, '', `#/reports/${key}?${new URLSearchParams(shown)}`);
    body.setAttribute('aria-busy', 'true');
    try {
      const r = await api.get(`/api/reports/${key}`, p);
      if (me === turn) draw(r);
    } catch (e) { if (me === turn) body.replaceChildren(errorPanel(e.message, load)); } finally { if (me === turn) body.removeAttribute('aria-busy'); }
  }
  function draw(r) {
    heading.querySelector('h1').textContent = r.title;
    document.title = `${r.title} | ${state.settings.shop_name || 'طب یار'}`;
    const period = r.from ? `، از ${fmt.date(r.from)} تا ${fmt.date(r.to)}` : r.to ? `، تا ${fmt.date(r.to)}` : '';
    const firstText = r.columns.find(c => c.type === 'text')?.key;
    const table = dataTable({
      rows: r.rows, pageSize: 100, exportName: r.title + period.replaceAll('/', '-'), empty: 'در این بازه و با این فیلترها چیزی ثبت نشده است.',
      onrow: r.rows.some(x => x.link) ? x => { if (x.link) go(x.link); } : null,
      columns: r.columns.map(c => ({ ...c, tones: c.tones && Object.fromEntries(Object.entries(c.tones).map(([v, tone]) => [v, [v, tone]])), render: c.key === firstText ? x => x.link ? h('a', { href: x.link }, x[c.key] || '—') : x[c.key] : undefined })),
    });
    const c = r.chart, draw = c && (c.type === 'line' || c.labels.length > 60 ? lineChart : barChart);
    body.replaceChildren(...[
      r.summary?.length && h('div', { class: 'stats' }, r.summary.map(t => statTile({ label: t.label, value: fmt[t.type](t.value), tone: t.value < 0 ? 'bad' : t.tone }))),
      c && card(null, draw({ labels: c.labels, series: c.series, format: c.format, title: r.title, height: 230 })),
      r.note && h('p', { class: 'hint report-note' }, r.note), table].filter(Boolean));
  }
  await load();
}
