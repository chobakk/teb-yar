// Entry form of a purchase invoice: new, edit, copy, or from an order.
import { h, api, can, state, fmt, jalali, go, button, card, confirmBox, toast, busy, pageHead, field, form, select, textInput, textArea, moneyInput, qtyInput, percentInput, dateInput, enterNext, onScan, newRequestId, lookup, searchProducts } from '../../ui.js';
import { supplierPicker, supplierOf, productPicker, newProduct, payBlock, saveBar, saveKey, factorOf, enter, rowIcon } from './common.js';

const productOf = i => ({ id: i.product_id, name: i.product_name, code: i.product_code, units: i.units, track_serial: i.track_serial, track_expiry: i.track_expiry, is_service: i.is_service, sale_price: i.sale_price });

/** Starting values for the form: a stored purchase, a copy of one, the open part of an order, or nothing. */
async function startFrom(query, purchase) {
  if (purchase) return { ...purchase, supplier: { id: purchase.supplier_id, label: purchase.supplier_name, payment_days: purchase.payment_days }, lines: purchase.items.map(i => ({ ...i, product: productOf(i) })) };
  if (query.copy) {
    const p = await api.get(`/api/purchases/${query.copy}`);
    return { supplier: { id: p.supplier_id, label: p.supplier_name, payment_days: p.payment_days }, warehouse_id: p.warehouse_id, invoice_discount: p.invoice_discount, freight: p.freight, other_cost: p.other_cost, note: p.note,
      lines: p.items.map(i => ({ product: productOf(i), unit_id: i.unit_id, unit_qty: i.unit_qty, price: i.price, discount: i.discount, tax_rate: i.tax_rate })) };
  }
  if (query.order) {
    const o = await api.get(`/api/purchase-orders/${query.order}`), open = o.items.filter(i => i.left_qty > 0);
    return { order_id: o.id, order_number: o.number, supplier: { id: o.supplier_id, label: o.supplier_name, payment_days: o.payment_days }, note: o.note,
      lines: (open.length ? open : o.items).map(i => ({ product: productOf(i), unit_id: i.unit_id, unit_qty: open.length ? i.left_qty : i.qty, price: i.price, tax_rate: defaultTax(i) })) };
  }
  return { supplier: await supplierOf(query), lines: [] };
}
const defaultTax = p => state.settings.tax_enabled === '1' ? p.tax_rate ?? Number(state.settings.tax_rate) : 0;

export async function purchaseForm(el, { query = {}, purchase }) {
  const [start, levels, warehouses] = await Promise.all([startFrom(query, purchase), lookup('price_levels'), lookup('warehouses')]);
  const editing = !!purchase, requestId = newRequestId(), mayPrice = can('products.edit');
  let rows = [], quote = null, seq = 0, timer = 0, dueTyped = editing;

  // ---- header ----
  const supplier = supplierPicker({ value: start.supplier, onpick: s => { pay.supplier = s?.id ?? null; setDue(); changed(); } });
  const head = form([
    { name: 'supplier_id', label: 'تأمین‌کننده', type: 'custom', input: supplier, required: true, span: 2, validate: v => v ? null : 'تأمین‌کننده را انتخاب کنید.' },
    { name: 'supplier_invoice_no', label: 'شماره فاکتور تأمین‌کننده', value: start.supplier_invoice_no, dir: 'ltr' },
    { name: 'doc_date', label: 'تاریخ خرید', type: 'date', required: true, value: start.doc_date ?? jalali.today(), validate: v => v > jalali.today() ? 'تاریخ خرید نمی‌تواند بعد از امروز باشد.' : null },
    { name: 'warehouse_id', label: 'انبار', type: 'select', required: true, options: warehouses, value: start.warehouse_id ?? warehouses[0]?.id },
    { name: 'due_date', label: 'سررسید پرداخت', type: 'date', value: start.due_date, validate: (v, all) => v && v < all.doc_date ? 'سررسید قبل از تاریخ خرید است.' : null },
    { name: 'note', label: 'توضیح', value: start.note, span: 2 },
  ], { columns: 4, onsubmit: () => add.focus() });
  const duplicate = h('p', { class: 'form-error', hidden: true });
  function setDue() {
    if (!dueTyped && head.input('doc_date').value) head.input('due_date').value = jalali.addDays(head.input('doc_date').value, supplier.item?.payment_days ?? 0);
  }
  head.input('due_date').addEventListener('change', () => { dueTyped = true; });
  head.addEventListener('change', () => { setDue(); changed(); });

  // ---- lines ----
  const body = h('tbody');
  const add = productPicker({ warehouse: () => head.input('warehouse_id').value, onpick: p => { enter(addRow({ product: p }).qty); } });
  const heads = ['', 'کالا', 'واحد', 'تعداد', 'قیمت واحد', 'تخفیف ردیف', 'مالیات ٪', 'جمع', mayPrice && 'قیمت فروش تازه', ''].filter(t => t !== false);
  const lines = h('div', { class: 'table-wrap', hidden: true }, h('table', { class: 'lines' }, h('thead', h('tr', heads.map(t => h('th', { scope: 'col' }, t)))), body));
  const nothing = h('p', { class: 'hint' }, 'کالا را جست‌وجو کنید یا بارکد آن را بخوانید. بعد از تعداد و قیمت، Enter شما را به کالای بعدی می‌برد.');

  function addRow(v) {
    const p = v.product, r = { id: v.id, product: p };
    const label = t => ({ 'aria-label': `${t}، ${p.name}` });
    const unitId = v.unit_id ?? p.scanned_unit_id ?? p.units[0].unit_id;
    // The unit stored on an old line stays offered even if the product no longer has it.
    const units = p.units.some(u => u.unit_id === unitId) ? p.units : [...p.units, { unit_id: unitId, name: v.unit_name, factor: v.unit_factor }];
    r.unit = select(units.map(u => ({ value: u.unit_id, label: u.factor === 1000 ? u.name : `${u.name} (${fmt.qty(u.factor)} تایی)` })), { value: unitId, ...label('واحد'), disabled: units.length < 2 });
    let factor = factorOf(units, unitId);
    r.qty = qtyInput({ value: v.unit_qty ?? 1000, ...label('تعداد') });
    r.price = moneyInput({ value: v.price ?? (p.purchase_price ? Math.round(p.purchase_price * factor / 1000) : null), ...label('قیمت واحد') });
    r.discount = moneyInput({ value: v.discount || null, ...label('تخفیف') });
    r.tax = percentInput({ value: (v.tax_rate ?? defaultTax(p)) || null, ...label('درصد مالیات') });
    r.total = h('td', { class: 'n' });
    r.sale = moneyInput({ placeholder: p.sale_price ? fmt.money(p.sale_price) : '', ...label('قیمت فروش تازه') });
    r.lot = textInput({ value: v.lot_no ?? '', dir: 'ltr' });
    r.mfg = dateInput({ value: v.mfg_date });
    r.expiry = dateInput({ value: v.expiry_date });
    r.serials = textArea({ value: v.serials?.join('\n') ?? '', rows: 2, dir: 'ltr', 'data-noscan': '' });
    r.levels = mayPrice ? levels.filter(l => l.id !== 1).map(l => ({ id: l.id, input: moneyInput() , name: l.name })) : [];
    r.note = h('div', { class: 'hint' });
    r.unit.addEventListener('change', () => {
      const next = factorOf(units, r.unit.value);
      if (r.price.value) r.price.value = Math.round(r.price.value * next / factor);
      factor = next;
    });
    const serialHint = () => { r.serialField?.querySelector('.hint')?.replaceChildren(`هر سریال در یک خط. ${fmt.num(serialsOf(r).length)} از ${fmt.qty(baseQty())} وارد شده.`); };
    const baseQty = () => Math.round((r.qty.value ?? 0) * factor / 1000);
    r.serialField = p.track_serial ? field('شماره‌های سریال', r.serials, { hint: ' ', required: true, span: 2 }) : null;
    const extra = h('div', { class: 'form', style: { '--cols': 4, padding: '4px 0 10px' } }, !p.is_service && [field('سری ساخت', r.lot), field('تاریخ تولید', r.mfg), field('تاریخ انقضا', r.expiry, { required: !!p.track_expiry }), r.serialField], r.levels.map(l => field(`قیمت ${l.name}`, l.input)));
    const more = h('tr', { hidden: !(p.track_serial || p.track_expiry || v.lot_no || v.expiry_date || v.mfg_date) }, h('td'), h('td', { colspan: heads.length - 1 }, extra));
    const toggle = rowIcon('chevron-down', 'سری ساخت، انقضا و قیمت‌های دیگر', () => { more.hidden = !more.hidden; if (!more.hidden) more.querySelector('input,textarea')?.focus(); });
    r.no = h('td', { class: 'n muted' });
    r.main = h('tr', r.no, h('td', { style: { minWidth: '190px' } }, h('div', p.name), r.note), h('td', r.unit), h('td', r.qty), h('td', r.price), h('td', r.discount), h('td', r.tax), r.total, mayPrice && h('td', r.sale),
      h('td', { class: 'row-actions' }, extra.childElementCount ? toggle : null, rowIcon('trash', `حذف ${p.name}`, () => { rows = rows.filter(x => x !== r); r.main.remove(); more.remove(); changed(); add.focus(); }, true)));
    // Quantity, price, next product: the other boxes are reached with Tab or the mouse.
    r.price.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); e.stopPropagation(); (more.hidden ? add : more.querySelector('input,textarea')).focus(); } });
    r.unit.style.width = '110px'; r.tax.style.minWidth = '64px'; r.qty.style.minWidth = '72px';
    enterNext(r.main, () => add.focus());
    enterNext(more, () => add.focus());
    r.main.addEventListener('focusin', () => r.main.scrollIntoView({ block: 'nearest' }));
    for (const x of [r.serials, r.qty]) x.addEventListener('input', serialHint);
    r.unit.addEventListener('change', serialHint);
    serialHint();
    rows.push(r);
    body.append(r.main, more);
    changed();
    return r;
  }
  const serialsOf = r => r.serials.value.split(/[\n,،]+/).map(s => s.trim()).filter(Boolean);

  const stopScan = onScan(async code => {
    try {
      const p = (await searchProducts(code, { warehouse_id: head.input('warehouse_id').value })).find(x => x.exact);
      if (p) {
        const same = rows.findLast(r => r.product.id === p.id && (!p.scanned_unit_id || r.unit.value === p.scanned_unit_id));
        if (same) { same.qty.value = (same.qty.value ?? 0) + 1000; same.qty.dispatchEvent(new Event('input', { bubbles: true })); } else addRow({ product: p });
        enter((same ?? rows.at(-1)).qty);
      } else if (mayPrice) {
        const made = await newProduct(code, () => head.input('warehouse_id').value);
        if (made) enter(addRow({ product: made }).qty);
      } else toast(`کالایی با بارکد ${code} پیدا نشد.`, 'error');
    } catch (e) { toast(e.message, 'error'); }
  });

  // ---- totals ----
  const money = { invoice_discount: moneyInput({ value: start.invoice_discount || null }), freight: moneyInput({ value: start.freight || null }), other_cost: moneyInput({ value: start.other_cost || null }) };
  const out = Object.fromEntries(['gross', 'item_discount', 'tax', 'total'].map(k => [k, h('span', { class: 'n' }, '0')]));
  const problem = h('p', { class: 'form-error', role: 'status', hidden: true });
  const totals = card('جمع فاکتور', h('div', { class: 'stack' },
    h('div', { class: 'totals' }, 'جمع ردیف‌ها', out.gross, 'تخفیف ردیف‌ها', out.item_discount, 'مالیات', out.tax),
    field('تخفیف کل فاکتور', money.invoice_discount), field('کرایه حمل', money.freight), field('هزینه‌های دیگر', money.other_cost, { hint: 'کرایه و هزینه‌ها روی بهای کالاها پخش می‌شود و جزو بدهی به تأمین‌کننده است.' }), problem));
  enterNext(totals, () => save());
  const pay = payBlock({ optional: true });
  const settled = editing ? purchase.total - purchase.remaining : 0;
  const grand = h('strong', { class: 'n', style: { fontSize: '18px' } }), rest = h('span', { class: 'hint' });

  const itemBody = r => ({
    id: r.id, product_id: r.product.id, unit_id: r.unit.value, unit_qty: r.qty.value ?? 0, price: r.price.value ?? 0, discount: r.discount.value ?? 0, tax_rate: r.tax.value ?? 0,
    lot_no: r.lot.value.trim(), mfg_date: r.mfg.value ?? '', expiry_date: r.expiry.value ?? '', serials: r.product.track_serial ? serialsOf(r) : [],
    prices: Object.fromEntries([[1, r.sale.value], ...r.levels.map(l => [l.id, l.input.value])].filter(x => x[1])),
  });
  const payload = () => {
    const v = head.values();
    return { ...v, due_date: v.due_date ?? '', order_id: start.order_id ?? 0, ...Object.fromEntries(Object.entries(money).map(([k, i]) => [k, i.value ?? 0])), items: rows.map(itemBody) };
  };
  function changed() {
    rows.forEach((r, i) => { r.no.textContent = i + 1; });
    lines.hidden = !rows.length; nothing.hidden = !!rows.length;
    clearTimeout(timer);
    timer = setTimeout(() => recount().catch(() => {}), 200);
  }
  /** Asks the server for all amounts and shows them. */
  async function recount() {
    clearTimeout(timer);
    const me = ++seq;
    if (!rows.length) { quote = null; show(); return; }
    try {
      const q = await api.post('/api/purchases/quote', { ...payload(), id: purchase?.id });
      if (me !== seq) return;
      quote = q; problem.hidden = true; show();
    } catch (e) {
      if (me === seq) { problem.textContent = e.message; problem.hidden = false; }
      throw e;
    }
  }
  function show() {
    const t = quote?.totals ?? { gross: 0, item_discount: 0, tax: 0, total: 0 };
    for (const k of Object.keys(out)) out[k].textContent = fmt.money(t[k]);
    grand.textContent = fmt.money(t.total, { unit: true });
    rows.forEach((r, i) => {
      const q = quote?.items[i];
      r.total.textContent = q ? fmt.money(q.net + q.tax) : '';
      const price = r.sale.value ?? r.product.sale_price;
      const loss = !r.product.is_service && q && price && price < q.unit_cost;
      r.note.replaceChildren(q && !r.product.is_service ? `بهای هر واحد پایه ${fmt.money(q.unit_cost)}` : '', loss ? h('div', { class: 'neg' }, 'از قیمت فروش بیشتر است') : '');
    });
    const d = quote?.duplicate;
    duplicate.hidden = !d;
    if (d) duplicate.replaceChildren('این شماره فاکتور از همین تأمین‌کننده قبلاً ثبت شده است: ', h('a', { href: `#/purchases/${d.id}`, target: '_blank' }, `خرید ${d.number}`), ` در ${fmt.date(d.doc_date)}`);
    pay.due = t.total - settled;
    showRest();
  }
  const showRest = () => { rest.textContent = rows.length ? `ماندهٔ بدهی: ${fmt.money(Math.max(0, pay.due - pay.paid), { unit: true })}` : ''; };
  pay.addEventListener('change', showRest); pay.addEventListener('input', showRest);

  // ---- save ----
  const saveBtn = button('ذخیره (F9)', { primary: true, icon: 'check', onclick: () => save() });
  const save = () => busy(saveBtn, async () => {
    if (!head.validate()) return;
    if (!rows.length) { toast('دست‌کم یک کالا اضافه کنید.', 'error'); add.focus(); return; }
    const lame = rows.find(r => !r.qty.value);
    if (lame) { toast(`تعداد «${lame.product.name}» را وارد کنید.`, 'error'); lame.qty.focus(); return; }
    await recount();
    if (!pay.validate()) return;
    const body = { ...payload(), ...pay.value, version: purchase?.version, reason: reason?.value.trim() ?? '' };
    const sameNo = editing && body.supplier_id === purchase.supplier_id && body.supplier_invoice_no === purchase.supplier_invoice_no;
    if (quote.duplicate && !sameNo && !await confirmBox(`فاکتور ${body.supplier_invoice_no} از این تأمین‌کننده قبلاً در خرید ${quote.duplicate.number} ثبت شده است. باز هم ثبت شود؟`, { okLabel: 'ثبت شود' })) return;
    body.confirm_duplicate = !!quote.duplicate;
    const free = rows.filter(r => !r.price.value).map(r => r.product.name);
    if (free.length && !editing && !await confirmBox(`قیمت این کالاها خالی است و رایگان ثبت می‌شوند:\n${free.join('\n')}`, { okLabel: 'رایگان ثبت شود' })) return;
    const res = editing ? await api.put(`/api/purchases/${purchase.id}`, body, { requestId }) : await api.post('/api/purchases', body, { requestId });
    toast(editing ? `خرید ${res.number} ویرایش شد.` : `خرید ${res.number} ثبت شد.`);
    go(`#/purchases/${res.id}`);
  });
  const reason = editing ? textInput({}) : null;

  el.append(
    pageHead(editing ? `ویرایش خرید ${purchase.number}` : 'خرید تازه', { sub: start.order_number && `از سفارش شماره ${start.order_number}`, actions: [button('انصراف', { onclick: () => history.length > 1 ? history.back() : go('#/purchases') })] }),
    h('div', { class: 'stack' },
      card(null, h('div', { class: 'stack' }, head, duplicate)),
      card('کالاها', h('div', { class: 'stack' }, h('div', { style: { maxWidth: '480px' } }, add), nothing, lines)),
      h('div', { class: 'split' }, card('پرداخت', h('div', { class: 'stack' }, settled > 0 && h('p', `تا حالا ${fmt.money(settled, { unit: true })} از این فاکتور تسویه شده است.`), pay, reason && field('دلیل ویرایش', reason, { hint: 'در تاریخچهٔ سند می‌ماند.' }))), totals)),
    saveBar(saveBtn, h('div', { class: 'toolbar' }, 'مبلغ کل:', grand, rest)));
  for (const x of [body, totals]) { x.addEventListener('input', changed); x.addEventListener('change', changed); }
  const stopKey = saveKey(save);
  pay.supplier = supplier.value;
  for (const v of start.lines) addRow(v);
  if (!start.due_date) setDue();
  show();
  (start.supplier ? add : supplier).focus();
  return () => { stopScan(); stopKey(); clearTimeout(timer); seq++; };
}
