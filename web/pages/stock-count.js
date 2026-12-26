import { h, onScan, api, fmt, can, go, button, card, field, form, filterBar, dataTable, pageHead, tabs, statTile, badge, modal, confirmBox, picker, qtyInput, select, dateInput, toast, lookup, enterNext, newRequestId, searchProducts, jalali, norm, historyBox } from '../ui.js';
import { askSerials, goodsTable, kv, printDocument, productLink, scanProduct, statusBadge, STATUS } from './stock-lines.js';

const money = () => can('products.cost');

// ---------- list ----------
function list(el) {
  let filters = {};
  const table = dataTable({
    title: 'انبارگردانی‌ها', columns: [{ key: 'number', label: 'شماره', type: 'num' }, { key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'warehouse_name', label: 'انبار' },
      { key: 'counted', label: 'شمرده‌شده', render: r => `${fmt.num(r.counted)} از ${fmt.num(r.items)}` }, money() && { key: 'short_value', label: 'کسری', type: 'money' }, money() && { key: 'over_value', label: 'اضافه', type: 'money' }, { key: 'note', label: 'توضیح' }, { key: 'user_name', label: 'ثبت‌کننده' },
      { key: 'status', label: 'وضعیت', type: 'badge', tones: { ...STATUS, posted: ['ثبت نهایی', 'ok'] } }],
    load: p => api.get('/api/stock-counts', { ...filters, ...p }), onrow: r => go(`#/stock-count/${r.id}`), rowClass: r => r.status === 'void' ? 'muted' : '', empty: 'هنوز انبارگردانی انجام نشده است.',
  });
  const report = () => {
    let f = {};
    const t = dataTable({
      title: 'کسری و اضافهٔ انبار', landscape: true, columns: [{ key: 'doc_date', label: 'تاریخ', type: 'date' }, { key: 'number', label: 'انبارگردانی', type: 'node', render: r => h('a', { href: `#/stock-count/${r.count_id}` }, r.number), exportValue: r => r.number }, { key: 'warehouse_name', label: 'انبار' }, { key: 'code', label: 'کد' }, { key: 'name', label: 'کالا', type: 'node', render: productLink, exportValue: r => r.name },
        { key: 'system_qty', label: 'موجودی برنامه', type: 'qty' }, { key: 'counted_qty', label: 'شمارش', type: 'qty' }, { key: 'short_qty', label: 'کسری', type: 'qty', sum: true }, { key: 'over_qty', label: 'اضافه', type: 'qty', sum: true }, money() && { key: 'short_value', label: 'ارزش کسری', type: 'money', sum: true }, money() && { key: 'over_value', label: 'ارزش اضافه', type: 'money', sum: true }],
      load: p => api.get('/api/stock/count-differences', { ...f, ...p }), empty: 'در شمارش‌های ثبت‌شده اختلافی نیست.',
    });
    return h('div', filterBar([{ name: 'q', label: 'کالا' }, { name: 'warehouse_id', label: 'انبار', type: 'select', options: lookup('warehouses') }, { name: 'side', label: 'نوع', type: 'select', options: [{ value: 'short', label: 'کسری' }, { value: 'over', label: 'اضافه' }] }, { name: 'range', label: 'تاریخ', type: 'daterange', value: 'all' }],
      ({ range, ...v }) => { f = { ...v, ...range }; t.reload(); }), t);
  };
  el.append(pageHead('انبارگردانی', { sub: 'شمارش واقعی کالاها و اصلاح خودکار موجودی', actions: [{ label: 'شروع انبارگردانی', icon: 'plus', primary: true, run: start }] }), tabs([
    { key: 'list', label: 'انبارگردانی‌ها', render: () => h('div', filterBar([{ name: 'warehouse_id', label: 'انبار', type: 'select', options: lookup('warehouses') }, { name: 'status', label: 'وضعیت', type: 'select', options: [{ value: 'open', label: 'باز' }, { value: 'posted', label: 'ثبت نهایی' }, { value: 'void', label: 'باطل' }] }], v => { filters = v; table.reload(); }), table) },
    { key: 'report', label: 'گزارش کسری و اضافه', render: report }]));
}

async function start() {
  const chosen = new Map(), chips = h('div', { class: 'toolbar' }), requestId = newRequestId();
  const draw = () => chips.replaceChildren(...[...chosen].map(([id, name]) => button(name, { icon: 'close', title: `حذف ${name}`, onclick: () => { chosen.delete(id); draw(); } })));
  const f = form([
    { name: 'warehouse_id', label: 'انبار', type: 'select', required: true, options: await lookup('warehouses') },
    { name: 'scope', label: 'چه کالاهایی شمرده شود؟', type: 'select', required: true, options: [{ value: 'all', label: 'همهٔ کالاهای این انبار' }, { value: 'category', label: 'یک دسته' }, { value: 'products', label: 'کالاهای انتخابی' }] },
    { name: 'category_id', label: 'دسته', type: 'select', options: await lookup('categories'), span: 'full', visible: v => v.scope === 'category' },
    { name: 'products', label: 'کالاها', type: 'custom', span: 'full', visible: v => v.scope === 'products', input: picker({ search: searchProducts, clearOnPick: true, placeholder: 'نام، کد یا بارکد کالا…', onpick: p => { if (p && !p.is_service) { chosen.set(p.id, p.name); draw(); } } }) },
    { name: 'note', label: 'توضیح', span: 'full' },
  ]);
  modal({ title: 'شروع انبارگردانی', width: 600, body: [f, chips, h('p', { class: 'hint' }, 'هنگام شمارش می‌توانید به فروش ادامه دهید؛ برنامه گردش‌های بعد از شمارش هر کالا را حساب می‌کند.')], actions: [{ label: 'شروع', primary: true, run: async close => {
    if (!f.validate()) return;
    const r = await api.post('/api/stock-counts', { ...f.values(), products: undefined, product_ids: [...chosen.keys()] }, { requestId });
    close(); go(`#/stock-count/${r.id}`);
  } }, { label: 'انصراف' }] });
}

const voidCount = async (d, open) => {
  const ok = await confirmBox(open ? 'این شمارش لغو شود؟ موجودی تغییری نکرده است.' : `انبارگردانی شماره ${d.number} باطل شود؟ اصلاح‌های موجودی و سند حسابداری آن برمی‌گردد.`, { danger: true, reason: true, okLabel: open ? 'لغو شمارش' : 'ابطال' });
  if (!ok) return;
  await api.post(`/api/stock-counts/${d.id}/void`, ok); toast(open ? 'شمارش لغو شد.' : 'انبارگردانی باطل شد.'); go(open ? '#/stock-count' : `#/stock-count/${d.id}`);
};

// ---------- counting ----------
function count(el, d) {
  const id = d.id, dirty = new Set(), byId = new Map();
  let timer, saving = Promise.resolve(), show = 'all', text = '';
  const status = h('span', { class: 'hint', role: 'status' }), tiles = h('div', { class: 'stats' }), last = h('p', { class: 'hint', role: 'status' }, 'بارکد هر کالا را اسکن کنید؛ هر اسکن یکی به شمارش اضافه می‌کند. می‌توانید تعداد را دستی هم بنویسید.');
  const cost = r => r.diff_qty ? r.diff_value : 0;

  function prepare(r) {
    r.input = qtyInput({ value: r.counted_qty, 'aria-label': `شمارش ${r.name}`, placeholder: '—', style: { width: '110px' }, onfocus: () => r.input.select() });
    r.sys = h('span', { class: 'n' }); r.diff = h('span', { class: 'n' }); r.val = h('span', { class: 'n' });
    r.input.addEventListener('input', () => { r.counted_qty = r.input.value; touch(r); });
    byId.set(r.product_id, r);
    paint(r);
    return r;
  }
  function paint(r) {
    r.sys.replaceChildren(fmt.qty(r.changed ? r.live_qty : r.system_qty), ...(r.changed ? [h('small', { class: 'muted', title: 'بعد از شمارش، این کالا فروش یا جابه‌جایی داشته است. برنامه این گردش را حساب می‌کند و لازم نیست کاری بکنید.' }, ` (هنگام شمارش ${fmt.qty(r.system_qty)}) `), button('دوباره شمردم', { ghost: true, title: 'تعداد نوشته‌شده، شمارش جدیدٔ همین حالا است', onclick: () => { touch(r); flush(); } })] : []));
    const d = r.counted_qty === null ? null : r.counted_qty - r.system_qty;
    r.diff.textContent = d === null ? '' : d ? fmt.qty(d) : 'برابر'; r.diff.className = `n ${d < 0 ? 'neg' : d ? 'strong' : 'muted'}`;
    r.val.textContent = d && !dirty.has(r) ? fmt.money(r.diff_value) : '';
  }
  function stats() {
    const n = items.filter(r => r.counted_qty !== null), sum = f => n.reduce((s, r) => s + Math.max(f(r), 0), 0);
    tiles.replaceChildren(...[statTile({ label: 'شمرده‌شده', value: `${fmt.num(n.length)} از ${fmt.num(items.length)}` }), statTile({ label: 'کالای دارای اختلاف', value: fmt.num(n.filter(r => r.counted_qty !== r.system_qty).length) }),
      money() && statTile({ label: 'ارزش کسری', value: fmt.money(sum(r => -cost(r)), { unit: true }) }), money() && statTile({ label: 'ارزش اضافه', value: fmt.money(sum(cost), { unit: true }) })].filter(Boolean));
  }
  function touch(r) {
    dirty.add(r); paint(r); status.textContent = 'در حال ذخیره…';
    clearTimeout(timer); timer = setTimeout(() => flush().catch(() => {}), 600);
  }
  /** Saves what changed. One save at a time; a failed one stays marked and is tried with the next. */
  function flush() {
    clearTimeout(timer);
    return saving = saving.catch(() => {}).then(async () => {
      const send = [...dirty];
      if (!send.length) return;
      dirty.clear();
      const values = send.map(r => r.counted_qty);
      try {
        const got = await api.put(`/api/stock-counts/${id}`, { items: send.map((r, i) => ({ product_id: r.product_id, counted_qty: values[i] })) });
        for (const g of got.items) { const r = byId.get(g.product_id), typed = r.counted_qty; Object.assign(r, g); if (dirty.has(r)) r.counted_qty = typed; paint(r); }
        status.textContent = dirty.size ? 'در حال ذخیره…' : 'همه چیز ذخیره شد.'; stats();
      } catch (e) { send.forEach(r => dirty.add(r)); status.textContent = 'ذخیره نشد.'; toast(e.message, 'error'); throw e; }
    });
  }
  const items = d.items.map(prepare);

  const FILTER = { all: () => true, todo: r => r.counted_qty === null, diff: r => r.counted_qty !== null && r.counted_qty !== r.system_qty, moved: r => r.changed };
  const visible = () => items.filter(r => FILTER[show](r) && norm(`${r.name} ${r.code} ${r.barcode ?? ''}`).toLowerCase().includes(norm(text).toLowerCase()));
  const node = (key, label, value) => ({ key, label, type: 'node', render: r => value(r) });
  const table = dataTable({ rows: visible(), pageSize: 50, empty: 'کالایی در این فهرست نیست.', columns: [{ key: 'code', label: 'کد' }, { key: 'name', label: 'کالا' }, node('input', 'شمارش', r => r.input), { key: 'unit_name', label: 'واحد' }, node('sys', 'موجودی برنامه', r => r.sys), node('diff', 'اختلاف', r => r.diff), money() && node('val', 'ارزش اختلاف', r => r.val)] });
  enterNext(table);
  const redraw = () => table.setRows(visible());

  const find = picker({ search: q => searchProducts(q, { warehouse_id: d.warehouse_id }), clearOnPick: true, placeholder: 'یافتن یا افزودن کالا…', 'aria-label': 'یافتن یا افزودن کالا', onpick: p => p && locate(p.id).then(r => { r.input.focus(); r.input.select(); }).catch(e => toast(e.message, 'error')) });
  /** Brings a product into view, adding it to the count when it is not on the list. */
  async function locate(productId) {
    let r = byId.get(productId);
    if (!r) {
      const got = await api.put(`/api/stock-counts/${id}`, { items: [{ product_id: productId, counted_qty: null }] });
      r = prepare(got.items[0]); items.unshift(r);
    }
    if (!r.input.isConnected) { show = 'all'; text = ''; bar.set({ show: null, q: '' }); items.splice(items.indexOf(r), 1); items.unshift(r); table.reload(); redraw(); stats(); }
    r.input.closest('tr')?.scrollIntoView({ block: 'nearest' });
    return r;
  }
  let queue = Promise.resolve();
  const stopScan = onScan(code => { queue = queue.then(async () => {
    const hit = await scanProduct(code);
    if (!hit) return toast(`کالایی با بارکد ${code} پیدا نشد.`, 'error');
    if (hit.product.is_service) return toast(`«${hit.product.name}» خدمات است و شمارش نمی‌شود.`, 'error');
    const r = await locate(hit.product.id);
    r.counted_qty = (r.counted_qty ?? 0) + hit.factor; r.input.value = r.counted_qty; touch(r);
    last.replaceChildren('آخرین اسکن: ', h('strong', r.name), `، شمرده‌شده: ${fmt.qty(r.counted_qty)}`);
  }).catch(e => toast(e.message, 'error')); });

  const bar = filterBar([{ name: 'q', label: 'جستجو در فهرست' }, { name: 'show', label: 'نمایش', type: 'select', options: [{ value: 'todo', label: 'شمرده‌نشده' }, { value: 'diff', label: 'دارای اختلاف' }, { value: 'moved', label: 'گردش بعد از شمارش' }] }], v => { show = v.show ?? 'all'; text = v.q; table.reload(); redraw(); });

  const zero = button('شمرده‌نشده‌ها صفر است', { onclick: async () => {
    const left = items.filter(r => r.counted_qty === null);
    if (!left.length) return toast('همهٔ کالاها شمرده شده‌اند.', 'info');
    if (await confirmBox(`برای ${fmt.num(left.length)} کالای شمرده‌نشده عدد صفر ثبت شود؟ یعنی هیچ‌کدام در انبار نیست.`, { danger: true, okLabel: 'صفر ثبت شود' })) { for (const r of left) { r.counted_qty = 0; r.input.value = 0; touch(r); } }
  } });
  const sheet = () => printDocument({ branch: d.branch_id, title: `برگهٔ شمارش ${d.warehouse_name}`, info: [['انبارگردانی', d.number], ['تاریخ', fmt.date(jalali.today())]], columns: [{ label: '#', type: 'num' }, { label: 'کد' }, { label: 'کالا' }, { label: 'واحد' }, { label: 'شمارش' }], rows: visible().map((r, i) => [i + 1, r.code, r.name, r.unit_name, '']), signs: ['شمارنده', 'ناظر'] });
  el.append(pageHead(`انبارگردانی شماره ${d.number}`, { sub: `${d.warehouse_name}، شروع ${fmt.dateTime(d.created_at)}`, actions: [
    { label: 'بازگشت به فهرست', icon: 'arrow-right', run: async () => { await flush(); go('#/stock-count'); } }, { label: 'چاپ برگهٔ شمارش', icon: 'print', run: sheet }, { label: 'لغو شمارش', icon: 'ban', danger: true, run: () => voidCount(d, true) },
    { label: 'ثبت نهایی', icon: 'check', primary: true, run: async () => { await flush(); await finish(d); } }] }),
  tiles, h('div', { class: 'toolbar', style: { marginBlock: '14px' } }, h('div', { style: { flex: '1 1 260px', maxWidth: '420px' } }, find), zero, status), last, bar, table);
  stats();
  find.focus();
  return () => { stopScan(); flush().catch(() => {}); };
}

/** Last look before the count changes the stock: totals, goods that moved, serials and expiry dates that are still needed. */
async function finish(d) {
  const fresh = await api.get(`/api/stock-counts/${d.id}`), counted = fresh.items.filter(r => r.counted_qty !== null), diff = counted.filter(r => r.diff_qty), moved = counted.filter(r => r.changed);
  if (!counted.length) return toast('هنوز هیچ کالایی شمرده نشده است.', 'error');
  const extra = new Map(), needs = [], requestId = newRequestId();
  for (const r of diff) {
    if (!r.track_serial && !(r.track_expiry && r.diff_qty > 0)) continue;
    const e = { product_id: r.product_id, serials: [] }, n = Math.abs(r.diff_qty) / 1000, info = await api.get(`/api/stock/products/${r.product_id}`, { warehouse_id: d.warehouse_id });
    extra.set(r.product_id, e);
    const b = !!r.track_serial && button(`${r.diff_qty > 0 ? 'سریال‌های اضافه' : 'سریال‌های گم‌شده'} (0 از ${fmt.num(n)})`, { icon: 'barcode', onclick: async () => {
      const got = await askSerials({ name: r.name, inbound: r.diff_qty > 0, value: e.serials, available: r.diff_qty > 0 ? [] : info.serials.map(s => s.serial), count: n });
      if (got) { e.serials = got; b.lastChild.textContent = `${fmt.num(got.length)} سریال وارد شد`; }
    } });
    const batch = info.lots.at(-1), date = !!r.track_expiry && r.diff_qty > 0 && dateInput({ value: batch?.expiry_date, onchange: () => { e.expiry_date = date.value ?? ''; } });
    if (date) { e.expiry_date = batch?.expiry_date ?? ''; e.lot_no = batch?.lot_no ?? ''; e.mfg_date = batch?.mfg_date ?? ''; }
    needs.push(h('div', { class: 'toolbar' }, h('strong', { style: { flex: 1 } }, r.name), b, date && field('انقضای کالای اضافه', date)));
  }
  const sum = s => counted.reduce((t, r) => t + Math.max(s * (r.diff_value ?? 0), 0), 0), when = dateInput({ value: jalali.today() });
  const dialog = modal({ title: 'ثبت نهایی انبارگردانی', width: 640, body: [
    kv([['شمرده‌شده', `${fmt.num(counted.length)} کالا`], ['شمرده‌نشده', counted.length < fresh.items.length && `${fmt.num(fresh.items.length - counted.length)} کالا؛ موجودی آن‌ها تغییر نمی‌کند`], ['دارای اختلاف', `${fmt.num(diff.length)} کالا`], ['ارزش کسری', money() && fmt.money(sum(-1), { unit: true })], ['ارزش اضافه', money() && fmt.money(sum(1), { unit: true })]]),
    moved.length ? h('div', h('p', 'این کالاها بعد از شمارش گردش داشته‌اند. اختلاف همان زمان شمارش ثبت می‌شود و گردش‌های بعدی سر جای خود می‌ماند:'), goodsTable([{ key: 'name', label: 'کالا' }, { key: 'counted_qty', label: 'شمارش', type: 'qty' }, { key: 'system_qty', label: 'موجودی هنگام شمارش', type: 'qty' }, { key: 'live_qty', label: 'موجودی الان', type: 'qty' }, { key: 'after', label: 'موجودی بعد از ثبت', type: 'qty' }], moved.map(r => ({ ...r, after: Math.max(r.live_qty + r.diff_qty, 0) })))) : null,
    needs.length ? h('div', { class: 'stack' }, h('h3', 'این موارد را کامل کنید'), needs) : null, h('div', { style: { maxWidth: '220px' } }, field('تاریخ سند', when))],
  actions: [{ label: 'ثبت و اصلاح موجودی', primary: true, run: async close => {
    await api.post(`/api/stock-counts/${d.id}/post`, { doc_date: when.value, extra: [...extra.values()] }, { requestId });
    close(); toast('انبارگردانی ثبت شد و موجودی اصلاح شد.'); go(`#/stock-count/${d.id}`);
  } }, { label: 'ادامهٔ شمارش' }] });
  return dialog;
}

// ---------- finished count ----------
function view(el, d) {
  const live = d.status === 'posted' && can('stock.count'), title = `انبارگردانی شماره ${d.number}`, counted = d.items.filter(r => r.counted_qty !== null), diff = counted.filter(r => r.diff_qty);
  const columns = [{ key: 'code', label: 'کد' }, { key: 'name', label: 'کالا' }, { key: 'system_qty', label: 'موجودی برنامه', type: 'qty' }, { key: 'counted_qty', label: 'شمارش', type: 'qty' }, { key: 'diff_qty', label: 'اختلاف', type: 'qty' }, { key: 'unit_name', label: 'واحد' }, money() && { key: 'diff_value', label: 'ارزش اختلاف', type: 'money', sum: true }].filter(Boolean);
  const box = h('div'), sum = s => diff.reduce((t, r) => t + Math.max(s * (r.diff_value ?? 0), 0), 0);
  const draw = all => box.replaceChildren(dataTable({ title: all ? 'همهٔ کالاهای شمرده‌شده' : 'کالاهای دارای اختلاف', exportName: title, rows: all ? counted : diff, columns, empty: 'اختلافی پیدا نشد؛ شمارش با برنامه برابر بود.',
    toolbar: [select([{ value: false, label: 'فقط اختلاف‌ها' }, { value: true, label: 'همه' }], { value: all, 'aria-label': 'نمایش', style: { width: '150px' }, onchange: e => draw(e.target.value) })] }));
  draw(false);
  el.append(pageHead(title, { actions: [
    { label: 'بازگشت به فهرست', icon: 'arrow-right', run: () => go('#/stock-count') },
    { label: 'چاپ', icon: 'print', run: () => printDocument({ branch: d.branch_id, title: `${title}: کسری و اضافه`, info: [['تاریخ', fmt.date(d.doc_date)], ['انبار', d.warehouse_name], ['ثبت‌کننده', d.user_name], ['شمرده‌شده', `${fmt.num(counted.length)} کالا`]], columns, rows: diff.map(r => columns.map(c => r[c.key])), foot: columns.map(c => c.key === 'name' ? 'جمع' : c.sum ? sum(1) - sum(-1) : ''), note: d.note, signs: ['شمارنده', 'انباردار', 'مدیر'] }) },
    live && { label: 'باز کردن و اصلاح شمارش', icon: 'edit', run: async () => {
      const ok = await confirmBox('اصلاح‌های این شمارش برمی‌گردد و می‌توانید تعدادها را درست کنید و دوباره ثبت نهایی بزنید.', { reason: true, okLabel: 'باز کردن شمارش' });
      if (!ok) return;
      await api.post(`/api/stock-counts/${d.id}/reopen`, ok); go(`#/stock-count/${d.id}`);
    } },
    live && { label: 'ابطال', icon: 'ban', danger: true, run: () => voidCount(d, false) },
  ].filter(Boolean) }),
  h('div', { class: 'stats' }, statTile({ label: 'شمرده‌شده', value: `${fmt.num(counted.length)} کالا` }), statTile({ label: 'دارای اختلاف', value: fmt.num(diff.length) }), money() && statTile({ label: 'ارزش کسری', value: fmt.money(sum(-1), { unit: true }), tone: sum(-1) ? 'bad' : '' }), money() && statTile({ label: 'ارزش اضافه', value: fmt.money(sum(1), { unit: true }) })),
  card(null, kv([['وضعیت', d.status === 'posted' ? badge('ثبت نهایی', 'ok') : statusBadge(d.status)], ['دلیل ابطال', d.void_reason], ['انبار', d.warehouse_name], ['تاریخ', fmt.date(d.doc_date)], ['ثبت نهایی', fmt.dateTime(d.posted_at)], ['ثبت‌کننده', d.user_name], ['توضیح', d.note]])), box, can('audit.view') ? card('تاریخچه', historyBox('stock_count', d.id)) : '');
}

export default { title: 'انبارگردانی', async render(el, { id }) {
  if (!id) return list(el);
  const d = await api.get(`/api/stock-counts/${id}`);
  return d.status === 'open' && can('stock.count') ? count(el, d) : view(el, d);
} };
