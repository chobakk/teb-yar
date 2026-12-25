// Quick add, and the full product form.
import { h, api, form, field, modal, toast, go, can, tabs, pageHead, button, busy, card, select, checkbox, textInput, textArea, qtyInput, dateInput, lookup, clearLookups, newRequestId, fmt, jalali, enterNext, confirmBox } from '../../ui.js';
import { refPicker, refValue, lines, thumb, shrinkImage } from './common.js';

const forget = () => { for (const n of ['categories', 'brands', 'units']) clearLookups(n); };

/** Small dialog for the usual case. onsaved(id) runs after each product. */
export async function quickAdd({ barcode, onsaved } = {}) {
  const [warehouses, units] = await Promise.all([can('stock.docs') ? lookup('warehouses') : [], lookup('units')]);
  let f, requestId;
  const body = h('div');
  const fresh = (keep = {}) => {
    requestId = newRequestId();
    f = form([
      { name: 'name', label: 'نام کالا', required: true, span: 'full' },
      { name: 'barcode', label: 'بارکد', dir: 'ltr', value: barcode, hint: 'با بارکدخوان بخوانید یا خالی بگذارید' },
      { name: 'unit', label: 'واحد', type: 'custom', input: refPicker('units', { value: keep.unit ?? { id: units[0]?.id, label: units[0]?.name } }) },
      { name: 'category', label: 'دسته', type: 'custom', input: refPicker('categories', { value: keep.category }) },
      { name: 'brand', label: 'برند', type: 'custom', input: refPicker('brands', { value: keep.brand }) },
      { name: 'purchase_price', label: 'قیمت خرید', type: 'money' },
      { name: 'sale_price', label: 'قیمت فروش', type: 'money' },
      warehouses.length > 0 && { name: 'qty', label: 'موجودی فعلی', type: 'qty', hint: 'اگر کالا الان در مغازه هست، تعداد آن را بنویسید' },
      warehouses.length > 1 && { name: 'warehouse_id', label: 'انبار', type: 'select', required: true, options: warehouses, value: keep.warehouse_id },
    ]);
    barcode = undefined;
    body.replaceChildren(f);
  };
  const save = async () => {
    if (!f.validate()) return null;
    const v = f.values(), ref = n => refValue(n, f.input(n));
    const r = await api.post('/api/products', {
      name: v.name, barcodes: v.barcode ? [{ barcode: v.barcode }] : [], ...ref('unit'), ...ref('category'), ...ref('brand'), purchase_price: v.purchase_price ?? 0, sale_price: v.sale_price ?? 0,
      opening: v.qty > 0 ? [{ warehouse_id: v.warehouse_id ?? warehouses[0].id, qty: v.qty }] : [],
    }, { requestId });
    forget();
    toast(`«${v.name}» با کد ${r.code} ثبت شد.`);
    onsaved?.(r.id);
    return { ...v, unit: f.input('unit').item, category: f.input('category').item, brand: f.input('brand').item };
  };
  fresh();
  modal({
    title: 'کالای تازه', width: 620, body, actions: [
      { label: 'ثبت و کالای بعدی', primary: true, run: async () => {
        const last = await save();
        if (last) { fresh(await listed(last)); f.input('name').focus(); }
      } },
      { label: 'ثبت و بستن', run: async close => { if (await save()) close(); } },
      { label: 'فرم کامل', run: close => { close(); go('#/products/new'); } },
    ],
  });
}
/** A name that was new a moment ago is in the list now. */
async function listed(v) {
  const out = { ...v };
  for (const [key, list] of [['unit', 'units'], ['category', 'categories'], ['brand', 'brands']]) if (v[key]?.id === 'new') {
    const x = (await lookup(list)).find(r => r.name === v[key].label);
    out[key] = x ? { id: x.id, label: x.name } : null;
  }
  return out;
}

/** The whole form as a page; id empty = new product. */
export async function renderForm(el, id, { copy } = {}) {
  const [p, units, levels, warehouses] = await Promise.all([id || copy ? api.get(`/api/products/${id || copy}`) : {}, lookup('units'), lookup('price_levels'), can('stock.docs') ? lookup('warehouses') : []]);
  if (copy) Object.assign(p, { code: '', name: `${p.name} (رونوشت)`, barcodes: [], image_id: null, moved: false, used: false, updated_at: undefined, active: 1 });
  const locked = !!p.moved || (!!p.is_service && !!p.used), requestId = newRequestId(), seeCost = !id || can('products.cost');
  const ref = (key, name = p[`${key}_name`]) => p[`${key}_id`] ? { id: p[`${key}_id`], label: name } : null;
  const base = refPicker('units', { value: ref('unit') ?? { id: units[0]?.id, label: units[0]?.name } });

  // ---- 1: identity
  const main = form([
    { name: 'name', label: 'نام کالا', required: true, value: p.name, span: 'full' },
    { name: 'code', label: 'کد کالا', value: p.code, dir: 'ltr', placeholder: 'خودکار', hint: 'خالی بماند، برنامه کد می‌دهد' },
    { name: 'unit', label: 'واحد اصلی', type: 'custom', input: base, hint: 'موجودی و قیمت با این واحد است' },
    { name: 'category', label: 'دسته', type: 'custom', input: refPicker('categories', { value: ref('category') }) },
    { name: 'brand', label: 'برند', type: 'custom', input: refPicker('brands', { value: ref('brand') }) },
    { name: 'model', label: 'مدل', value: p.model },
    { name: 'is_service', label: 'خدمات است (موجودی ندارد)', type: 'checkbox', value: !!p.is_service, disabled: locked },
  ]);
  const isService = () => main.input('is_service').value;
  const picture = imageBox(p.image_id);

  const extra = lines(v => {
    const unit = refPicker('units', { value: v ? { id: v.unit_id, label: v.unit_name } : null, placeholder: 'مثلاً کارتن' }), factor = qtyInput({ value: v?.factor });
    return { unit, el: h('div', { class: 'form', style: { '--cols': 2, flex: '1 1 300px' } }, field('هر', unit), field('برابر است با چند واحد اصلی', factor)),
      value: () => unit.item || factor.value ? { ...refValue('unit', unit), factor: factor.value ?? 0 } : null };
  }, p.units ?? [], 'واحد فرعی');
  const barcodes = lines(v => {
    const code = textInput({ value: v?.barcode, dir: 'ltr', 'aria-label': 'بارکد', placeholder: 'بارکد', style: { flex: '2 1 180px', width: 'auto' } });
    const unit = select([], { value: v?.unit_id || 0, 'aria-label': 'واحد این بارکد', style: { flex: '1 1 110px', width: 'auto' } });
    const fill = () => {
      const more = extra.rows().map(r => r.unit.item).filter(x => x && x.id !== 'new').map(x => ({ value: x.id, label: x.label }));
      const now = unit.value;
      unit.setOptions([{ value: 0, label: base.item?.label ?? 'واحد اصلی' }, ...more]);
      unit.value = more.some(x => x.value === now) ? now : 0;
      unit.hidden = !more.length;
    };
    unit.setOptions([{ value: v?.unit_id || 0, label: v?.unit_name || 'واحد اصلی' }]);
    queueMicrotask(fill);
    return { fill, el: h('div', { style: { display: 'flex', gap: '8px', flex: '1 1 220px', flexWrap: 'wrap' } }, code, unit), value: () => code.value.trim() ? { barcode: code.value.trim(), unit_id: unit.hidden ? 0 : unit.value } : null };
  }, p.barcodes?.length ? p.barcodes : [undefined], 'بارکد دیگر');
  extra.addEventListener('change', () => barcodes.rows().forEach(r => r.fill()));
  base.addEventListener('change', () => barcodes.rows().forEach(r => r.fill()));

  // ---- 2: prices
  const own = Object.fromEntries((p.prices ?? []).map(x => [x.level_id, x.price]));
  const taxOn = p.tax_rate !== null && p.tax_rate !== undefined;
  const price = form([
    seeCost && { name: 'purchase_price', label: 'قیمت خرید', type: 'money', value: p.purchase_price },
    { name: 'sale_price', label: `قیمت فروش (${levels.find(l => l.id === 1)?.name ?? 'خرده'})`, type: 'money', value: p.sale_price },
    ...levels.filter(l => l.id !== 1).map(l => ({ name: `level_${l.id}`, label: `قیمت ${l.name}`, type: 'money', value: own[l.id], hint: 'خالی بماند، قیمت خرده حساب می‌شود' })),
    { name: 'discount_rate', label: 'تخفیف همیشگی کالا', type: 'percent', value: p.discount_rate || null },
    { name: 'tax', label: 'مالیات', type: 'select', required: true, value: taxOn ? 'own' : 'default', options: [{ value: 'default', label: 'طبق تنظیمات برنامه' }, { value: 'own', label: 'درصد جداگانه' }] },
    { name: 'tax_rate', label: 'درصد مالیات این کالا', type: 'percent', value: taxOn ? p.tax_rate : null, required: true, visible: v => v.tax === 'own', hint: 'برای کالای معاف صفر بنویسید' },
    id && { name: 'reason', label: 'دلیل تغییر قیمت', span: 'full', placeholder: 'اختیاری؛ در تاریخچهٔ قیمت می‌ماند', visible: v => (seeCost && (v.purchase_price ?? 0) !== p.purchase_price) || (v.sale_price ?? 0) !== p.sale_price || levels.some(l => l.id !== 1 && (v[`level_${l.id}`] ?? 0) !== (own[l.id] ?? 0)) },
  ]);
  const margin = h('p', { class: 'hint', 'aria-live': 'polite' });
  const showMargin = () => {
    const v = price.values(), buy = v.purchase_price, sell = v.sale_price;
    margin.textContent = seeCost && buy > 0 && sell > 0 ? `سود هر واحد: ${fmt.money(sell - buy, { unit: true })} (${fmt.percent(Math.round((sell - buy) * 10000 / buy))} روی قیمت خرید)` : '';
    margin.classList.toggle('neg', sell < buy);
  };
  price.addEventListener('input', showMargin); showMargin();

  // ---- 3: stock
  const stock = form([
    { name: 'min_stock', label: 'حداقل موجودی', type: 'qty', value: p.min_stock || null, hint: 'وقتی موجودی به این عدد برسد، برنامه خبر می‌دهد' },
    { name: 'track_expiry', label: 'تاریخ انقضا دارد', type: 'checkbox', value: !!p.track_expiry, disabled: locked },
    { name: 'track_serial', label: 'هر دستگاه شمارهٔ سریال دارد', type: 'checkbox', value: !!p.track_serial, disabled: locked },
  ], { columns: 3 });
  const openDate = dateInput({ value: jalali.today() });
  const opening = lines(() => openingRow(stock, price, warehouses), warehouses.length && !locked ? [undefined] : [], 'سری یا انبار دیگر');
  const openCard = card('موجودی اولیه', h('p', { class: 'hint' }, 'کالایی که الان در مغازه دارید. اگر موجودی ندارید، این قسمت را خالی بگذارید.'), field('تاریخ موجودی', openDate), h('div', { style: { height: '10px' } }), opening);
  openCard.querySelector('.field').style.maxWidth = '200px';
  const stockTab = h('div', { class: 'stack' }, stock,
    locked ? h('p', { class: 'hint' }, 'برای این کالا سند انبار ثبت شده است؛ برای همین نوع کالا، سریال و انقضا دیگر عوض نمی‌شود. موجودی را از صفحهٔ «ورود، خروج و ضایعات» یا «انبارگردانی» اصلاح کنید.')
      : warehouses.length ? openCard : h('p', { class: 'hint' }, 'برای ثبت موجودی اولیه، دسترسی «ورود، خروج، انتقال و ضایعات» لازم است.'),
    card('واحدهای فرعی', h('p', { class: 'hint' }, 'اگر کالا را کارتنی یا بسته‌ای هم می‌خرید یا می‌فروشید، تعداد داخل هر کدام را بنویسید.'), extra));
  const noStock = h('p', { class: 'hint' }, 'این مورد خدمات است و موجودی انبار ندارد.');

  // ---- 4: details
  const attrs = lines(v => {
    const name = textInput({ value: v?.name, placeholder: 'مثلاً رنگ', 'aria-label': 'نام ویژگی' }), value = textInput({ value: v?.value, placeholder: 'مثلاً سفید', 'aria-label': 'مقدار ویژگی' });
    return { el: h('div', { style: { display: 'grid', gridTemplateColumns: '1fr 2fr', gap: '8px', flex: '1 1 220px' } }, name, value), value: () => name.value.trim() && value.value.trim() ? { name: name.value.trim(), value: value.value.trim() } : null };
  }, p.attrs?.length ? p.attrs : [undefined], 'ویژگی دیگر');
  const about = textArea({ value: p.description, rows: 5 });

  const panel = (...nodes) => { const box = h('div', { class: 'stack form-panel' }, nodes); enterNext(box); return box; };
  const first = panel(h('div', { class: 'split' }, h('div', { class: 'stack' }, main, card('بارکدها', barcodes)), card('تصویر کالا', picture)));
  const second = panel(price, margin), third = panel(stockTab, noStock), fourth = panel(card('ویژگی‌ها', attrs), field('توضیحات', about));
  const sync = () => { const s = isService(); stockTab.hidden = s; noStock.hidden = !s; };
  main.addEventListener('change', sync); sync();

  const t = tabs([{ key: 'main', label: 'مشخصات', render: () => first }, { key: 'price', label: 'قیمت', render: () => second }, { key: 'stock', label: 'انبار و واحدها', render: () => third }, { key: 'more', label: 'ویژگی‌ها و توضیحات', render: () => fourth }]);
  const check = async (key, f) => {
    if (f.validate()) return true;
    t.value = key;
    await new Promise(requestAnimationFrame); // the panel must be visible to take the focus
    f.validate();
    return false;
  };

  async function save() {
    if (!await check('main', main) || !await check('price', price) || (!isService() && !await check('stock', stock))) return;
    const m = main.values(), v = price.values(), s = stock.values(), open = isService() || locked ? [] : opening.values();
    if (open.some(o => o.unit_cost === null) && !(v.purchase_price > 0) && !await confirmBox('قیمت خرید این کالا را ننوشته‌اید. ارزش موجودی اولیه صفر ثبت می‌شود و سود فروش آن درست نخواهد بود. باز هم ثبت شود؟', { okLabel: 'ثبت با ارزش صفر' })) return;
    const image_id = await picture.save();
    const body = {
      name: m.name, code: m.code, model: m.model, is_service: m.is_service, ...refValue('unit', base), ...refValue('category', main.input('category')), ...refValue('brand', main.input('brand')),
      barcodes: barcodes.values(), units: isService() ? [] : extra.values(), attrs: attrs.values(), description: about.value, image_id,
      ...(seeCost ? { purchase_price: v.purchase_price ?? 0 } : {}), sale_price: v.sale_price ?? 0, discount_rate: v.discount_rate ?? 0, tax_rate: v.tax === 'own' ? v.tax_rate : null,
      prices: levels.filter(l => l.id !== 1 && v[`level_${l.id}`] > 0).map(l => ({ level_id: l.id, price: v[`level_${l.id}`] })),
      min_stock: s.min_stock ?? 0, track_expiry: s.track_expiry, track_serial: s.track_serial, opening: open, opening_date: openDate.value ?? '', reason: v.reason ?? '', updated_at: p.updated_at,
    };
    const r = id ? await api.put(`/api/products/${id}`, body) : await api.post('/api/products', body, { requestId });
    forget();
    toast(id ? 'تغییرات کالا ذخیره شد.' : `کالا با کد ${r.code} ثبت شد.`);
    go(`#/products/${r.id}`);
  }
  const saveBtn = button(id ? 'ذخیرهٔ تغییرات' : 'ثبت کالا', { primary: true, icon: 'check' });
  saveBtn.addEventListener('click', () => busy(saveBtn, save));
  el.append(pageHead(id ? `ویرایش ${p.name}` : 'کالای تازه', { sub: 'ذخیره: Ctrl+S', actions: [saveBtn, button('انصراف', { onclick: () => go(id ? `#/products/${id}` : '#/products') })] }), t);
  first.querySelector('input').focus();
  const keys = e => { if (e.ctrlKey && e.code === 'KeyS') { e.preventDefault(); if (!document.querySelector('dialog[open]')) saveBtn.click(); } };
  document.addEventListener('keydown', keys);
  return () => document.removeEventListener('keydown', keys);
}

/** One batch of opening stock; its fields follow the serial and expiry choices of the form. */
function openingRow(stock, price, warehouses) {
  const flags = () => ({ serial: stock.input('track_serial').value, expiry: stock.input('track_expiry').value });
  const f = form([
    { name: 'warehouse_id', label: 'انبار', type: 'select', required: true, options: warehouses },
    { name: 'qty', label: 'تعداد', type: 'qty', visible: () => !flags().serial },
    { name: 'serials', label: 'شماره‌های سریال', type: 'textarea', rows: 3, dir: 'ltr', 'data-noscan': true, hint: 'هر سریال در یک سطر', visible: () => flags().serial },
    { name: 'unit_cost', label: 'بهای هر واحد', type: 'money', placeholder: 'مثل قیمت خرید' },
    { name: 'lot_no', label: 'سری ساخت', dir: 'ltr' },
    { name: 'expiry_date', label: 'تاریخ انقضا', type: 'date', visible: () => flags().expiry },
  ], { columns: warehouses.length > 1 ? 5 : 4 });
  if (warehouses.length < 2) f.firstChild.style.display = 'none';
  f.style.flex = '1 1 300px';
  stock.addEventListener('change', () => f.dispatchEvent(new Event('change')));
  return { el: f, value() {
    const v = f.values(), serials = (v.serials ?? '').split(/[\n,،]+/).map(s => s.trim()).filter(Boolean);
    const qty = flags().serial ? serials.length * 1000 : v.qty;
    return qty > 0 ? { warehouse_id: v.warehouse_id, qty, unit_cost: v.unit_cost, lot_no: v.lot_no, expiry_date: v.expiry_date ?? '', serials } : null;
  } };
}

function imageBox(imageId) {
  let id = imageId ?? null, file = null, shown = null;
  const view = h('div'), input = h('input', { type: 'file', accept: 'image/*', hidden: true, onchange: () => { if (input.files[0]) take(input.files[0]); input.value = ''; } });
  const choose = button('انتخاب تصویر', { icon: 'image', onclick: () => input.click() });
  const drop = button('حذف تصویر', { icon: 'trash', ghost: true, onclick: () => { id = null; file = null; draw(); } });
  const take = f => busy(choose, async () => { file = await shrinkImage(f); draw(); });
  const draw = () => {
    if (shown) { URL.revokeObjectURL(shown); shown = null; }
    if (file) { shown = URL.createObjectURL(file); view.replaceChildren(h('img', { src: shown, alt: 'تصویر کالا', style: { maxWidth: '100%', maxHeight: '220px' } })); } else view.replaceChildren(thumb(id, 140));
    drop.hidden = !file && !id;
  };
  draw();
  const el = h('div', { class: 'stack', style: { justifyItems: 'center', gap: '10px' } }, view, h('div', { class: 'toolbar' }, choose, drop), input);
  el.addEventListener('dragover', e => e.preventDefault());
  el.addEventListener('drop', e => { e.preventDefault(); if (e.dataTransfer.files[0]) take(e.dataTransfer.files[0]); });
  /** Uploads a new picture once and returns the image id. */
  el.save = async () => {
    if (file) { id = (await api.upload('/api/attachments', file, { owner_type: 'product', owner_id: 0 })).id; file = null; draw(); }
    return id;
  };
  return el;
}
