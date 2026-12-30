// Fast sale screen: #/pos, #/pos/{id} edits, ?copy=id copies, ?draft=1 makes a pre-invoice, ?customer=id starts with a customer.
import { h, fmt, state, can, api, button, icon, field, select, picker, qtyInput, moneyInput, textInput, dateInput, numberInput, lookup, modal, confirmBox, form, toast, go, searchProducts, searchCustomers, onScan, norm, jalali, emptyState, badge, newRequestId } from '../ui.js';
import { rawValue } from '../ui/dom.js';
import { openCarts, keep, newCart, isEmpty, current, show, drop, addProduct, payload, cartFrom } from './sales/cart.js';
import { discountInput, balanceText, loadSale, shareButton } from './sales/common.js';
import { openPay } from './sales/pay.js';
import { printSale } from '../print/sales.js';

const CSS = `
.page-pos { display: grid; grid-template-columns: minmax(0, 1fr) 292px; gap: 12px 16px; align-items: start; }
.pos-tabs { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.pos-tab { display: inline-flex; align-items: center; background: var(--paper); border: 1px solid var(--line); border-radius: var(--radius); }
.pos-tab > button { display: inline-flex; gap: 6px; align-items: center; min-height: 34px; padding: 2px 12px; border: 0; background: none; border-radius: var(--radius); }
.pos-tab > button + button { padding: 2px 8px; color: var(--ink-2); } .pos-tab.on { border-color: var(--primary); background: var(--primary-soft); font-weight: 700; }
.pos-tabs .hint { margin-inline-start: auto; }
.pos-main { display: grid; gap: 12px; min-width: 0; }
.pos-find { display: grid; grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); gap: 12px; }
.pos-find .input { height: 44px; font-size: 15px; } .pos-find .field > label { display: flex; gap: 8px; }
.pos-customer { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 6px; } .pos-customer .btn { height: 44px; }
.pos-lines { border: 1px solid var(--line); border-radius: 16px; background: var(--paper); overflow: auto; min-height: 220px; max-height: max(260px, calc(100dvh - 372px)); }
.pos-lines .lines td { vertical-align: top; } .pos-lines .lines .name { min-width: 150px; padding-block: 9px; line-height: 1.5; } .pos-lines .lines .name small { display: block; color: var(--ink-2); }
.pos-lines .lines .input { min-width: 0; } .pos-lines .lines input.input { padding-inline: 8px; } .pos-lines .lines .discount > input.input { padding-left: 42px; } .pos-lines .lines td { padding-inline: 4px; } .pos-lines .col-price { min-width: 112px; width: 116px; } .pos-lines .col-unit { min-width: 84px; width: 84px; } .pos-lines .col-disc { min-width: 100px; width: 100px; } .pos-lines .col-sum { width: 104px; padding-block: 11px; font-weight: 700; } .pos-lines .col-qty { min-width: 122px; width: 126px; } .pos-lines .col-del { width: 40px; }
.pos-lines .extra { display: flex; flex-wrap: wrap; gap: 6px; margin-block-start: 4px; } .pos-lines .extra .btn { min-height: 30px; padding: 2px 10px; } .pos-lines .extra select { width: auto; max-width: 210px; height: 30px; padding-block: 0; }
.pos-lines .short { color: var(--bad); font-weight: 500; } .pos-lines .lines .name .rule { color: var(--ok); }
.stepper { display: grid; grid-template-columns: 32px minmax(48px, 1fr) 32px; } .stepper .btn { min-width: 32px; padding: 0; } .stepper .input { text-align: center; border-radius: 0; border-inline-width: 0; } .stepper > .btn:first-child { border-start-end-radius: 0; border-end-end-radius: 0; } .stepper > .btn:last-child { border-start-start-radius: 0; border-end-start-radius: 0; }
.discount { position: relative; } .discount > .input { padding-left: 54px; } .unit-switch { position: absolute; left: 4px; top: 4px; bottom: 4px; min-width: 32px; padding: 0 6px; border: 0; border-radius: 4px; background: #e6edee; font-size: 12.5px; line-height: 1; } .unit-switch:hover { background: #d9e3e5; } .unit-switch:disabled { background: none; }
.pos-options { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 8px 12px; } .pos-options .wide { grid-column: span 2; }
.pos-side { display: grid; gap: 12px; position: sticky; top: 0; padding: 16px; border-radius: 20px; background: var(--paper); }
.pos-side .totals { gap: 8px 12px; align-items: center; } .pos-side .totals > :nth-child(even) { text-align: end; } .pos-side .totals .discount, .pos-side .totals .input { width: 146px; }
.pos-total { padding: 10px 16px; border-radius: 14px; background: var(--teal-night); color: #dcebec; } .pos-total strong { color: var(--turquoise); } .pos-total span { display: block; } .pos-total strong { font-size: 27px; line-height: 1.4; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; } .pos-total strong small { font-size: 15px; font-weight: 500; }
.pos-side .buttons { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; } .pos-side .buttons > :first-child { grid-column: 1 / -1; min-height: 50px; font-size: 16px; } .pos-side .buttons .btn { padding-inline: 6px; }
.pos-who { font-size: 13px; }
.pay-dialog { display: grid; gap: 14px; } .pay-due { display: flex; justify-content: space-between; align-items: baseline; gap: 12px; flex-wrap: wrap; } .pay-total { font-size: 28px; line-height: 1.3; } .pay-view { display: grid; gap: 12px; min-height: 96px; align-content: start; } .pay-dialog .input.big { height: 48px; font-size: 20px; font-weight: 700; }
.pay-modes { display: flex; flex-wrap: wrap; gap: 6px; } .pay-modes label { position: relative; } .pay-modes input { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; cursor: pointer; } .pay-modes span { display: block; padding: 7px 15px; border: 1px solid var(--line-strong); border-radius: var(--radius); font-weight: 500; } .pay-modes input:checked + span { background: var(--primary); border-color: var(--primary); color: #fff; } .pay-modes input:focus-visible + span { outline: 2px solid var(--primary); outline-offset: 2px; }
.pay-change { display: flex; justify-content: space-between; align-items: baseline; font-size: 16px; min-height: 40px; } .pay-change strong { font-size: 24px; color: var(--ok); } .pay-change.bad strong { color: var(--bad); }
.pay-actions { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; } .serial-list { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); max-height: 320px; overflow: auto; }
.saved { display: grid; justify-items: center; gap: 4px; text-align: center; } .saved .icon { color: var(--ok); } .saved strong { font-size: 24px; } .saved .change { color: var(--ok); }
@media (max-width: 1080px) { .page-pos { grid-template-columns: minmax(0, 1fr); } .pos-side { position: static; } .pos-lines { max-height: none; } }
@media (max-width: 700px) {
  .pos-find { grid-template-columns: minmax(0, 1fr); } .pos-tabs .hint { display: none; } .pos-options .wide { grid-column: auto; }
  .pos-lines .lines, .pos-lines .lines tbody { display: block; } .pos-lines .lines thead { display: none; } .pos-lines .lines td { border: 0; padding: 0; width: auto !important; min-width: 0 !important; }
  .pos-lines .lines tr { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; padding: 10px; border-block-end: 1px solid var(--line); position: relative; } .pos-lines .lines .name { grid-column: 1 / -1; padding: 0 0 0 44px; } .pos-lines .col-del { position: absolute; left: 6px; top: 6px; } .pos-lines .lines .col-sum { grid-column: 1 / -1; padding: 0; text-align: end; }
}`;

export default {
  title: 'صندوق فروش',
  async render(el, { id, query }) {
    const [warehouses, users, levels] = await Promise.all([lookup('warehouses'), lookup('users'), lookup('price_levels')]);
    const fresh = o => newCart({ warehouse_id: warehouses[0]?.id ?? null, ...o });
    const carts = openCarts();
    if (id) show(carts.find(c => c.id === +id) ?? await cartFrom(await loadSale(id)));
    else if (query.copy) {
      show(await cartFrom(await loadSale(query.copy), true));
      history.replaceState(null, '', '#/pos'); // a second visit must not copy again
      toast('کالاها با قیمت امروز کپی شد.', 'info');
    } else if (query.draft || query.customer) {
      const customer = query.customer ? (await searchCustomers('').then(l => l.find(c => c.id === +query.customer))) ?? await api.get(`/api/customers/${query.customer}`).then(c => ({ id: c.id, label: c.name, name: c.name, phone: c.phone })) : null;
      show(fresh({ draft: !!query.draft, customer }));
      history.replaceState(null, '', '#/pos');
    } else if (!current() || current().id) show(openCarts().find(c => !c.id) ?? fresh());
    let cart = current(), q = null, rows = [], added = null, turn = 0, timer = 0, gone = false;

    // ---------- the parts of the screen ----------
    const tabs = h('nav', { class: 'pos-tabs', 'aria-label': 'فاکتورهای باز' });
    const find = picker({ search: findProducts, clearOnPick: true, placeholder: 'بارکد، نام یا کد کالا', 'aria-label': 'افزودن کالا', onpick: p => p && add(p, p.count) });
    const findCustomers = async q => { const list = await searchCustomers(q); return can('customers.edit') && q && !list[0]?.exact ? [...list, { id: 'new', label: `ثبت مشتری جدید: ${q}`, q }] : list; };
    const who = picker({ search: findCustomers, placeholder: 'مشتری متفرقه', onpick: c => { if (c?.id === 'new') { who.value = cart.customer; newCustomer(c.q); return; } cart.customer = c && { id: c.id, name: c.name, label: c.name, phone: c.phone }; cart.redeem_points = 0; changed(); drawTabs(); } });
    const addCustomer = can('customers.edit') && button('', { icon: 'plus', title: 'مشتری جدید (F7)', onclick: () => newCustomer() });
    const linesBox = h('div', { class: 'pos-lines' });
    const warehouse = select(warehouses, { onchange: e => { cart.warehouse_id = e.target.value; for (const i of cart.items) { i.lot_no = ''; i.serials = []; } draw(); } });
    const seller = select(users.filter(u => u.id), { placeholder: '—', onchange: e => set('seller_id', e.target.value) });
    const level = select(levels, { onchange: e => set('price_level_id', e.target.value) });
    const date = dateInput({ onchange: e => set('doc_date', e.target.value === jalali.today() ? null : e.target.value) });
    const note = textInput({ onchange: e => set('note', e.target.value.trim(), false) });
    const reason = textInput({ placeholder: 'اختیاری', onchange: e => set('reason', e.target.value.trim(), false) }), reasonField = field('دلیل ویرایش', reason);
    const options = h('div', { class: 'pos-options' }, warehouses.length > 1 && field('انبار', warehouse), field('فروشنده', seller), levels.length > 1 && field('سطح قیمت', level), field('تاریخ', date), h('div', { class: 'wide' }, field('توضیح روی فاکتور', note)), reasonField);

    const discount = discountInput({ label: 'تخفیف فاکتور', disabled: !can('sales.discount'), onchange: v => { cart.invoice_discount = v.amount ?? 0; cart.invoice_discount_rate = v.rate; changed(); } });
    const extra = moneyInput({ 'aria-label': 'حمل و خدمات', onchange: e => set('extra', e.target.value ?? 0) });
    const points = numberInput({ 'aria-label': 'استفاده از امتیاز', onchange: e => set('redeem_points', e.target.value ?? 0) });
    const customerInfo = h('div', { class: 'pos-who' }), sums = h('div', { class: 'totals' }), grand = h('strong'), grandLabel = h('span'), problem = h('p', { class: 'form-error', role: 'alert', hidden: true });
    const payBtn = button('', { primary: true, run: () => pay() }), saveBtn = button('', { run: () => cart.draft ? save({}, {}) : pay() }), printBtn = button('', { run: () => cart.draft ? save({}, { print: true }) : pay() });
    const holdBtn = button('نگه‌داشتن (F8)', { icon: 'pause', onclick: hold }), draftBtn = button('پیش‌فاکتور', { run: async () => { const was = cart.draft; cart.draft = true; if (!await save({}, {})) { cart.draft = was; paint(); } } });
    const side = h('section', { class: 'pos-side', 'aria-label': 'جمع فاکتور' }, customerInfo, sums, h('div', { class: 'pos-total', role: 'status' }, grandLabel, grand), problem, h('div', { class: 'buttons' }, payBtn, saveBtn, printBtn, holdBtn, draftBtn));
    el.append(h('style', CSS), tabs, h('div', { class: 'pos-main' }, h('div', { class: 'pos-find' }, field('کالا (F2)', find), field('مشتری (F6)', h('div', { class: 'pos-customer' }, who, addCustomer))), linesBox, options), side);

    // ---------- adding goods ----------
    /** '3*name' asks for three of it. */
    async function findProducts(text) {
      const m = /^(\d+(?:\.\d+)?)\s*[*×]\s*(.+)$/.exec(norm(text)), list = await searchProducts(m ? m[2] : text, { warehouse_id: cart.warehouse_id });
      return m ? list.map(p => ({ ...p, count: Math.round(m[1] * 1000), label: `${m[1]} × ${p.label}` })) : list;
    }
    function add(p, count = 1000) {
      const item = added = addProduct(cart, p, count), known = rows.find(r => r.item === item);
      if (known) { known.refresh(); changed(); } else draw();
      rows.find(r => r.item === item).el.scrollIntoView({ block: 'nearest' });
      if (p.track_serial) chooseSerials(item);
    }
    let scans = Promise.resolve(); // one after the other, in the order they were read
    const stopScan = onScan(code => {
      document.activeElement.blur(); find.focus(); // also stops the search that the scanner's keys had started
      scans = scans.then(async () => {
        const list = await api.get('/api/pick/products', { q: code, warehouse_id: cart.warehouse_id });
        if (gone) return;
        if (list.length === 1 && list[0].exact) add(list[0]); else toast(`کالایی با بارکد ${code} پیدا نشد.`, 'error');
      }).catch(e => toast(e.message, 'error'));
    });
    find.addEventListener('keydown', e => { // Enter on the empty box: change the quantity of the row added last
      if (e.key !== 'Enter') return; // with something typed, the picker takes the key
      const last = rows.find(r => r.item === added) ?? rows.at(-1);
      if (last) { e.preventDefault(); last.qty.focus(); last.qty.select(); }
    });

    // ---------- rows ----------
    function rowOf(item) {
      const p = item.product, tracked = !!p.track_serial;
      const qty = qtyInput({ value: item.unit_qty, disabled: tracked, 'aria-label': `تعداد ${p.name}`, oninput: () => { item.unit_qty = qty.value; changed(); } });
      const step = n => { const v = Math.max(1000, (item.unit_qty ?? 0) + n * 1000); item.unit_qty = v; qty.value = v; changed(); };
      qty.addEventListener('keydown', e => {
        if (e.key === 'Enter') { e.preventDefault(); find.focus(); }
        if (e.key === 'ArrowUp' || e.key === 'ArrowDown') { e.preventDefault(); step(e.key === 'ArrowUp' ? 1 : -1); }
      });
      const unit = p.units.length > 1 ? select(p.units.map(u => ({ value: u.unit_id, label: u.name })), { value: item.unit_id, 'aria-label': `واحد ${p.name}`, onchange: e => { item.unit_id = e.target.value; item.price = null; item.discount = null; changed(); } }) : h('div', { class: 'input', style: { border: 0, paddingInline: 0 } }, p.units[0]?.name);
      const price = moneyInput({ value: item.price, disabled: !can('sales.price'), 'aria-label': `قیمت ${p.name}`, onchange: () => { item.price = price.value; changed(); } });
      const disc = discountInput({ rate: item.discount_rate, amount: item.discount, label: `تخفیف ${p.name}`, disabled: !can('sales.discount'), onchange: v => { item.discount = v.amount; item.discount_rate = v.rate; changed(); } });
      for (const x of [price, ...disc.querySelectorAll('input')]) x.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); find.focus(); } });
      const sum = h('td', { class: 'col-sum n' }), info = h('small'), rule = h('small', { class: 'rule' }), extraBox = h('div', { class: 'extra' });
      if (tracked) extraBox.append(button('', { icon: 'barcode', onclick: () => chooseSerials(item) }));
      if (p.track_expiry) {
        const lot = select(api.get('/api/sales/batches', { product_id: p.id, warehouse_id: cart.warehouse_id, sale_id: cart.id }).then(b => b.lots.filter(l => l.lot_no).map(l => ({ value: l.lot_no, label: `${l.lot_no} · انقضا ${fmt.date(l.expiry_date)}${l.expiry_date < b.today ? ' (گذشته)' : ''} · موجودی ${fmt.qty(l.qty)}` }))),
          { value: item.lot_no || null, placeholder: 'سری ساخت: خودکار', 'aria-label': `سری ساخت ${p.name}`, onchange: () => { item.lot_no = lot.value ?? ''; changed(); } });
        extraBox.append(lot);
      }
      const remove = () => { cart.items = cart.items.filter(i => i !== item); draw(); find.focus(); };
      const tr = h('tr', { onkeydown: e => { if (e.key === 'Delete' && e.ctrlKey) { e.preventDefault(); remove(); } } }, h('td', { class: 'name' }, p.name, info, rule, extraBox.childElementCount > 0 && extraBox),
        h('td', { class: 'col-qty' }, tracked ? qty : h('div', { class: 'stepper' }, button('', { icon: 'plus', title: 'یکی بیشتر', tabindex: -1, onclick: () => step(1) }), qty, button('', { icon: 'minus', title: 'یکی کمتر', tabindex: -1, onclick: () => step(-1) }))),
        h('td', { class: 'col-unit' }, unit), h('td', { class: 'col-price' }, price), h('td', { class: 'col-disc' }, disc), sum, h('td', { class: 'col-del' }, button('', { icon: 'trash', ghost: true, title: 'حذف از فاکتور', onclick: remove })));
      const row = {
        item, el: tr, qty,
        refresh() {
          if (document.activeElement !== qty || tracked) qty.value = item.unit_qty;
          if (tracked) extraBox.firstChild.replaceChildren(icon('barcode'), item.serials.length ? `سریال: ${item.serials.join('، ')}` : 'انتخاب سریال');
        },
        /** r: the server's figures for this row. */
        paint(r) {
          if (document.activeElement !== price) price.value = r.price;
          disc.set(item.discount === null && item.discount_rate === null ? { rate: r.discount_rate, amount: r.discount } : { rate: item.discount_rate, amount: item.discount });
          rule.textContent = r.discount_rule ? `تخفیف: ${r.discount_rule}` : '';
          sum.textContent = fmt.money(r.total);
          info.className = r.short ? 'short' : '';
          info.textContent = [p.code, r.service ? 'خدمت' : r.short ? `موجودی کافی نیست: ${fmt.qty(r.stock)}` : `موجودی ${fmt.qty(r.stock)}`, r.tax ? `مالیات ${fmt.money(r.tax)}` : ''].filter(Boolean).join(' · ');
        },
      };
      row.refresh();
      return row;
    }

    async function chooseSerials(item) {
      const p = item.product, { serials } = await api.get('/api/sales/batches', { product_id: p.id, warehouse_id: cart.warehouse_id, sale_id: cart.id });
      const elsewhere = new Set(cart.items.filter(i => i !== item && i.product.id === p.id).flatMap(i => i.serials)), free = serials.filter(s => !elsewhere.has(s)), chosen = new Set(item.serials);
      const count = h('p', { role: 'status' }), list = h('div', { class: 'serial-list' });
      const paintList = () => {
        const text = norm(search.value).toUpperCase();
        list.replaceChildren(...free.filter(s => s.includes(text)).slice(0, 300).map(s => { const c = h('input', { type: 'checkbox', checked: chosen.has(s), onchange: () => { c.checked ? chosen.add(s) : chosen.delete(s); tell(); } }); return h('label', { class: 'check' }, c, h('span', { class: 'ltr' }, s)); }));
        if (!list.childElementCount) list.append(h('p', { class: 'hint' }, free.length ? 'این سریال در انبار نیست.' : 'سریالی از این کالا در انبار نیست.'));
      };
      const tell = () => { count.textContent = `${fmt.num(chosen.size)} سریال انتخاب شده`; };
      const search = textInput({ 'data-noscan': '', dir: 'ltr', placeholder: 'سریال را بخوانید یا بنویسید', 'aria-label': 'سریال', oninput: paintList });
      search.addEventListener('keydown', e => {
        if (e.key !== 'Enter') return;
        e.preventDefault(); e.stopPropagation();
        const text = norm(search.value).toUpperCase(), hits = free.filter(s => s.includes(text)), hit = free.find(s => s === text) ?? (text && hits.length === 1 ? hits[0] : null);
        if (hit) { chosen.add(hit); search.value = ''; paintList(); tell(); } else if (!text) ok.click(); else toast('این سریال در انبار نیست.', 'error');
      });
      paintList(); tell();
      const done = close => { item.serials = [...chosen]; item.unit_qty = chosen.size * 1000; close(); rows.find(r => r.item === item)?.refresh(); changed(); find.focus(); };
      const box = modal({ title: `سریال ${p.name}`, width: 520, body: [search, list, count], actions: [{ label: 'تأیید', primary: true, run: done }, { label: 'انصراف' }] }), ok = box.el.querySelector('footer .primary');
    }

    // ---------- customer ----------
    function newCustomer(typed = who.item ? '' : rawValue(who.control).trim()) {
      const isPhone = /^[\d۰-۹+ -]+$/.test(typed), requestId = newRequestId();
      const f = form([{ name: 'name', label: 'نام', required: true, value: isPhone ? '' : typed }, { name: 'phone', label: 'موبایل', dir: 'ltr', inputmode: 'tel', value: isPhone ? typed : '' }], { columns: 1 });
      modal({ title: 'مشتری جدید', width: 400, body: f, actions: [{ label: 'ذخیره', primary: true, run: async close => {
        if (!f.validate()) return;
        const v = f.values(), { id: cid } = await api.post('/api/customers', { ...v, active: true }, { requestId });
        cart.customer = { id: cid, name: v.name, label: v.name, phone: v.phone };
        close(); who.value = cart.customer; changed(); drawTabs(); find.focus();
      } }, { label: 'انصراف' }] });
    }

    // ---------- totals ----------
    function set(key, value, matters = true) { cart[key] = value; if (matters) changed(); else keep(); }
    function changed() { keep(); clearTimeout(timer); timer = setTimeout(ask, 40); }
    async function ask() {
      clearTimeout(timer); timer = 0;
      const me = ++turn;
      if (!cart.items.some(i => i.unit_qty > 0)) { q = null; say(null); paint(); return; }
      try {
        const ready = cart.items.filter(i => i.unit_qty > 0); // a row being typed in does not stop the others
        const r = await api.post('/api/sales/quote', { ...payload({ ...cart, items: ready }) });
        if (me !== turn || gone) return;
        q = r; say(null);
        ready.forEach((item, i) => rows.find(x => x.item === item)?.paint(r.items[i]));
      } catch (e) { if (me !== turn || gone) return; say(e.message); }
      paint();
    }
    const say = text => { problem.textContent = text ?? ''; problem.hidden = !text; };

    function paint() {
      const c = q?.customer, was = who.item?.id ?? null;
      if (was !== (cart.customer?.id ?? null)) who.value = cart.customer;
      customerInfo.replaceChildren(...(c && cart.customer ? [h('strong', c.name), h('div', `مانده حساب: ${balanceText(c.balance)}`), c.credit_limit > 0 && h('div', `سقف اعتبار: ${fmt.money(c.credit_limit, { unit: true })}`), c.points > 0 && state.settings.loyalty_enabled === '1' && h('div', `امتیاز: ${fmt.num(c.points)}`)].filter(Boolean) : []));
      customerInfo.hidden = !customerInfo.childElementCount;
      discount.set({ rate: cart.invoice_discount_rate, amount: cart.invoice_discount });
      if (document.activeElement !== extra) extra.value = cart.extra || null;
      if (document.activeElement !== points) points.value = cart.redeem_points || null;
      const line = (label, value) => [h('span', label), value instanceof Node ? value : h('span', fmt.money(value))];
      const kept = document.activeElement && sums.contains(document.activeElement) ? document.activeElement : null;
      sums.replaceChildren(...[
        line('جمع کالاها', q?.gross ?? 0), q?.item_discount > 0 && line('تخفیف ردیف‌ها', -q.item_discount), line('تخفیف فاکتور', discount),
        state.settings.loyalty_enabled === '1' && c?.points + cart.redeem_points > 0 && !cart.draft && line(`امتیاز${q?.points_value ? ` (${fmt.money(-q.points_value)})` : ''}`, points),
        q?.tax > 0 && line('مالیات', q.tax), line('حمل و خدمات', extra),
      ].filter(Boolean).flat());
      if (kept && document.activeElement !== kept) kept.focus();
      const text = fmt.money(q?.total ?? 0, { unit: true }).split(' ');
      grand.replaceChildren(text[0], ' ', h('small', text.slice(1).join(' ')));
      grandLabel.textContent = cart.id ? `${cart.status === 'draft' ? 'پیش‌فاکتور' : 'ویرایش فاکتور'} ${cart.number}` : cart.draft ? 'جمع پیش‌فاکتور' : 'جمع فاکتور';
      const none = !cart.items.length;
      payBtn.replaceChildren(icon('money'), cart.draft ? 'پرداخت و تبدیل به فاکتور (F4)' : 'پرداخت (F4)');
      saveBtn.replaceChildren(cart.draft ? 'ثبت پیش‌فاکتور (F9)' : 'ثبت (F9)'); printBtn.replaceChildren('ثبت و چاپ (F10)');
      for (const b of [payBtn, saveBtn, printBtn]) if (!b.classList.contains('busy')) b.disabled = none;
      draftBtn.hidden = cart.draft || cart.status === 'posted'; draftBtn.disabled = none; holdBtn.disabled = isEmpty(cart);
      const own = q?.price_level_locked;
      level.disabled = !!own; level.value = (own ? q.price_level_id : cart.price_level_id) ?? 1;
      level.title = own ? 'این مشتری سطح قیمت خودش را دارد.' : '';
    }

    // ---------- the open carts ----------
    const nameOf = c => c.id ? `${c.status === 'draft' ? 'پیش‌فاکتور' : 'فاکتور'} ${c.number}` : c.customer?.name ?? (c.draft ? 'پیش‌فاکتور جدید' : 'فاکتور جدید');
    function drawTabs() {
      const list = openCarts();
      tabs.replaceChildren(...list.map(c => h('div', { class: `pos-tab ${c === cart ? 'on' : ''}` }, h('button', { type: 'button', 'aria-current': c === cart ? 'true' : null, onclick: () => open(c) }, nameOf(c), c.items.length > 0 && badge(`${fmt.num(c.items.length)} قلم`)),
        !(list.length === 1 && isEmpty(c)) && h('button', { type: 'button', 'aria-label': `بستن ${nameOf(c)}`, title: 'بستن بدون ثبت', onclick: () => close(c) }, icon('close', 14)))),
        button('باز کردن فاکتور دیگر', { icon: 'plus', ghost: true, onclick: hold, disabled: isEmpty(cart) }), h('span', { class: 'hint' }, 'سه عدد با هم: 3*نام کالا  ·  Enter روی کادر خالی: تغییر تعداد'));
    }
    function draw() {
      rows = cart.items.map(rowOf);
      linesBox.replaceChildren(rows.length ? h('table', { class: 'lines' }, h('thead', h('tr', ['کالا', 'تعداد', 'واحد', 'قیمت', 'تخفیف', 'مبلغ', ''].map(t => h('th', { scope: 'col' }, t)))), h('tbody', rows.map(r => r.el)))
        : emptyState('بارکد را بخوانید یا نام کالا را بنویسید.'));
      drawTabs(); changed();
    }
    function open(c) {
      cart = c; show(c); q = null; say(null);
      warehouse.value = c.warehouse_id; seller.value = c.seller_id; date.value = c.doc_date ?? jalali.today(); note.value = c.note; reason.value = c.reason;
      reasonField.hidden = c.status !== 'posted'; draftBtn.hidden = c.draft;
      who.value = c.customer;
      draw(); paint(); find.focus();
    }
    function hold() { if (!isEmpty(cart)) open(fresh()); else find.focus(); }
    async function close(c) {
      if (c.items.length && !await confirmBox(c.id ? 'تغییرات این فاکتور ثبت نشده است. بدون ثبت بسته شود؟' : 'این فاکتور ثبت نشده است. کالاهای آن پاک شود؟', { okLabel: 'بستن بدون ثبت', danger: true })) return;
      drop(c);
      if (c === cart) open(current() ?? fresh()); else drawTabs();
    }

    // ---------- saving ----------
    async function pay() {
      if (!cart.items.length) return find.focus();
      await ask();
      if (!problem.hidden) return;
      const mine = cart, sell = { ...mine, draft: false };
      await openPay({ cart: sell, quote: p => api.post('/api/sales/quote', payload(sell, p)), save: async (p, o) => { const was = mine.draft; mine.draft = false; const done = await save(p, o); if (!done) mine.draft = was; return done; } });
    }
    /** Stores the invoice; asks first about anything unusual. Returns true when stored. */
    async function save(p, { print = false, change = 0 }) {
      const mine = cart, body = payload(mine, p), { warnings } = await api.post('/api/sales/quote', { ...body, check: true });
      if (warnings.length) {
        if (!await confirmBox(`${[...new Set(warnings.map(w => w.text))].join('\n')}\nفاکتور با همین وضعیت ثبت شود؟`, { okLabel: 'ثبت شود' })) return false;
        body.confirm = warnings.map(w => w.key);
      }
      const done = mine.id ? await api.put(`/api/sales/${mine.id}`, body, { requestId: mine.requestId }) : await api.post('/api/sales', body, { requestId: mine.requestId });
      drop(mine);
      if (gone) return true;
      if (print) printSale(done.id).catch(e => toast(e.message, 'error'));
      if (mine.id) { toast(`${mine.draft ? 'پیش‌فاکتور' : 'فاکتور'} ${done.number} ثبت شد.`); go(`#/sales/${done.id}`); return true; }
      open(openCarts().find(isEmpty) ?? fresh());
      setTimeout(() => saved(done, change, mine.draft)); // after the payment dialog has closed
      return true;
    }
    async function saved(s, change, draft) {
      const sale = await loadSale(s.id).catch(() => null);
      if (gone) return;
      modal({ title: draft ? 'پیش‌فاکتور ثبت شد' : 'فاکتور ثبت شد', width: 460, onclose: () => find.focus(), body: [h('div', { class: 'saved' }, icon('check', 40), h('span', `شماره ${s.number}`), h('strong', fmt.money(s.total, { unit: true })),
        change > 0 && h('p', { class: 'change' }, `بقیه پول مشتری: ${fmt.money(change, { unit: true })}`), !draft && s.remaining > 0 && h('p', `${fmt.money(s.remaining, { unit: true })} به حساب مشتری رفت.`)),
        h('div', { class: 'toolbar', style: { justifyContent: 'center' } }, button('چاپ', { icon: 'print', run: () => printSale(s.id) }), sale && shareButton(sale), h('a', { class: 'btn', href: `#/sales/${s.id}` }, 'دیدن فاکتور'))],
        actions: [{ label: 'فاکتور بعدی', primary: true }] });
    }

    // ---------- keys ----------
    const keys = e => {
      if (e.ctrlKey || e.altKey || e.metaKey || document.querySelector('dialog[open]')) return;
      const run = { F2: () => find.focus(), F4: () => payBtn.click(), F6: () => { who.focus(); who.control.select(); }, F7: () => addCustomer && newCustomer(), F8: hold, F9: () => saveBtn.click(), F10: () => printBtn.click() }[e.key];
      if (!run) return;
      e.preventDefault(); e.stopImmediatePropagation();
      if (e.key !== 'F7' && document.activeElement !== document.body) document.activeElement.blur(); // a field reports its last text on leaving
      run();
    };
    document.addEventListener('keydown', keys, true);
    who.addEventListener('keydown', e => { if (e.key === 'Enter' && !e.defaultPrevented) { e.preventDefault(); find.focus(); } });
    open(cart);
    return () => { gone = true; clearTimeout(timer); stopScan(); document.removeEventListener('keydown', keys, true); };
  },
};
