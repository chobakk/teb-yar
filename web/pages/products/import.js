// Excel import in three steps: file, columns, check.
import { h, api, pageHead, card, button, busy, select, dateInput, checkbox, field, statTile, dataTable, confirmBox, toast, go, can, fmt, jalali, lookup, clearLookups, state, icon, newRequestId } from '../../ui.js';

const STATUS = { new: ['کالای جدید', 'ok'], update: ['به‌روز می‌شود', 'info'], batch: ['سری دیگر', 'info'], skip: ['دست نمی‌خورد', 'muted'], error: ['ثبت نمی‌شود', 'bad'] };

/** from: one sheet of a workbook that is brought in on the page #/start: {file, sheet, back(), done(text)}. */
export async function renderImport(el, from) {
  const other = () => from ? button('بازگشت به برگه‌ها', { onclick: from.back }) : button('فایل دیگر', { onclick: fileStep });
  const steps = h('ol', { class: 'toolbar', style: { marginBlockEnd: '16px', gap: '20px' } }), box = h('div', { class: 'stack' });
  const s = { data: null, header: 0, mapping: {}, unit: state.settings.currency === 'rial' ? 'rial' : 'toman', update: true, warehouse: null, date: jalali.today() };
  const show = (n, ...nodes) => {
    steps.replaceChildren(...['انتخاب فایل', 'تطبیق ستون‌ها', 'بررسی و ثبت'].map((t, i) => h('li', { 'aria-current': i === n ? 'step' : null, style: { fontWeight: i === n ? 700 : 400, color: i === n ? 'var(--primary)' : 'var(--ink-2)' } }, `${fmt.num(i + 1)}. ${t}`)));
    box.replaceChildren(...nodes.filter(Boolean));
    document.getElementById('main')?.scrollTo(0, 0);
  };

  async function load(f, sheet) {
    if (!/\.xlsx$/i.test(f.name)) throw Object.assign(new Error('فقط فایل xlsx پذیرفته می‌شود. فایل را در اکسل باز کنید و با «Save As» از نوع Excel Workbook ذخیره کنید.'), { user: true });
    s.data = await api.upload('/api/products/import/read', f, { sheet });
    s.name = sheet ?? f.name; s.header = s.data.header_row; s.mapping = s.data.mapping;
    if (s.data.amount_unit) s.unit = s.data.amount_unit;
    return columnStep();
  }

  // ---------- 1 ----------
  function fileStep() {
    const input = h('input', { type: 'file', accept: '.xlsx', hidden: true, onchange: () => { const f = input.files[0]; input.value = ''; if (f) read(f); } });
    const choose = button('انتخاب فایل اکسل', { primary: true, icon: 'upload', onclick: () => input.click() });
    const read = f => busy(choose, () => load(f));
    const drop = h('div', { class: 'empty', style: { border: '2px dashed var(--line-strong)', borderRadius: '8px' }, ondragover: e => e.preventDefault(), ondrop: e => { e.preventDefault(); if (e.dataTransfer.files[0]) read(e.dataTransfer.files[0]); } },
      icon('excel', 32), h('p', 'فهرست کالاهایتان را اینجا رها کنید'), choose, input);
    const point = t => h('li', { style: { listStyle: 'disc', marginInlineStart: '20px' } }, t);
    show(0, drop, card('راهنما', h('ul', { class: 'stack', style: { gap: '4px' } },
      point('همان فایل خودتان را بدهید؛ لازم نیست ستون‌ها ترتیب خاصی داشته باشد. در مرحلهٔ بعد مشخص می‌کنید هر ستون چیست.'),
      point('سطر خالی، عنوان بالای جدول، عدد فارسی و جداکنندهٔ هزارگان مشکلی ندارد.'),
      point('هیچ چیز تا پایان مرحلهٔ سوم ذخیره نمی‌شود.'),
      point('اگر کالایی با همان کد، بارکد یا نام از قبل باشد، تکراری ساخته نمی‌شود.')),
    h('div', { style: { marginBlockStart: '12px' } }, button('دریافت فایل نمونهٔ خالی', { icon: 'download', run: () => api.download('/api/products/import/template', null, 'نمونه فهرست کالا.xlsx') }))));
  }

  // ---------- 2 ----------
  async function columnStep() {
    const warehouses = can('stock.docs') ? await lookup('warehouses') : [], d = s.data;
    const width = d.rows.reduce((n, r) => Math.max(n, r.length), 0), fields = d.fields.filter(f => f.key !== 'stock' || warehouses.length);
    if (!warehouses.length) delete s.mapping.stock;
    const table = h('div', { class: 'table-wrap', tabindex: 0 });
    const headerSel = select([{ value: -1, label: 'فایل سطر عنوان ندارد' }, ...d.rows.slice(0, 30).map((r, i) => ({ value: i, label: `سطر ${fmt.num(i + 1)}: ${r.filter(Boolean).slice(0, 4).join('، ').slice(0, 50) || 'خالی'}` }))], { value: s.header, onchange: async e => {
      s.header = e.target.value;
      s.mapping = s.header < 0 ? {} : (await api.post('/api/products/import/guess', { titles: d.rows[s.header] })).mapping;
      draw();
    } });
    const unit = select([{ value: 'toman', label: 'تومان' }, { value: 'rial', label: 'ریال' }], { value: s.unit, onchange: e => { s.unit = e.target.value; } });
    const warehouse = select(warehouses, { value: s.warehouse ?? warehouses[0]?.id, onchange: e => { s.warehouse = e.target.value; } });
    const date = dateInput({ value: s.date, onchange: () => {} });
    date.addEventListener('change', () => { s.date = date.value; });
    const update = checkbox('اگر کالا از قبل ثبت شده، اطلاعاتش به‌روز شود', { value: s.update, onchange: e => { s.update = e.target.checked; } });
    const stockFields = h('div', { class: 'form', style: { '--cols': 2 } }, field('موجودی در کدام انبار ثبت شود؟', warehouse), field('تاریخ موجودی اولیه', date));
    const missing = h('p', { class: 'form-error' });
    const next = button('ادامه و بررسی', { primary: true, run: checkStep });
    s.warehouse ??= warehouses[0]?.id ?? 0;

    function draw() {
      const at = col => Object.keys(s.mapping).find(k => s.mapping[k] === col) ?? null;
      const samples = d.rows.map((r, i) => ({ r, i })).slice(s.header + 1).filter(x => x.r.some(Boolean)).slice(0, 8);
      const choice = col => select(fields.map(f => ({ value: f.key, label: f.label })), { placeholder: 'وارد نشود', value: at(col), 'aria-label': `ستون ${fmt.num(col + 1)} چیست؟`, style: { minWidth: '130px', borderColor: at(col) ? 'var(--ok)' : null, background: at(col) ? undefined : 'var(--soft)' }, onchange: e => {
        const key = e.target.value;
        for (const k of Object.keys(s.mapping)) if (s.mapping[k] === col || k === key) delete s.mapping[k]; // one column per field
        if (key) s.mapping[key] = col;
        draw();
        table.querySelectorAll('select')[col]?.focus();
      } });
      const cols = Array.from({ length: width }, (_, i) => i).filter(c => d.rows.some(r => r[c]));
      table.replaceChildren(h('table', { class: 'data' }, h('thead',
        h('tr', h('th', ''), cols.map(c => h('th', s.header >= 0 && d.rows[s.header][c] || h('span', { class: 'muted' }, `ستون ${fmt.num(c + 1)}`))))),
      h('tbody', h('tr', h('td', { class: 'muted', style: { whiteSpace: 'nowrap' } }, 'چیست؟'), cols.map(c => h('td', choice(c)))),
        samples.map(({ r, i }) => h('tr', h('td', { class: 'muted' }, fmt.num(i + 1)), cols.map(c => h('td', { style: { maxWidth: '260px', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }, class: at(c) ? null : 'muted' }, r[c] ?? '')))))));
      const named = ['name', 'code', 'barcode'].some(k => k in s.mapping);
      missing.textContent = 'مشخص کنید کدام ستون «نام کالا» است.'; missing.hidden = named; next.disabled = !named;
      stockFields.hidden = !('stock' in s.mapping);
    }
    draw();
    show(1, h('p', `«${s.name}» با ${fmt.num(d.rows.length)} سطر خوانده شد. ببینید هر ستون درست شناخته شده است؛ اگر نه، از فهرست بالای همان ستون انتخاب کنید.`),
      card(null, h('div', { class: 'form', style: { '--cols': 2 } }, field('عنوان ستون‌ها در کدام سطر است؟', headerSel), field('قیمت‌های این فایل به چه واحدی است؟', unit)), h('div', { style: { height: '12px' } }), stockFields, update),
      missing, table, h('div', { class: 'toolbar' }, next, other()));
  }

  // ---------- 3 ----------
  const request = () => ({ rows: s.data.rows, header_row: s.header, mapping: s.mapping, amount_unit: s.unit, update_existing: s.update, warehouse_id: s.warehouse ?? 0, opening_date: s.date ?? '' });
  async function checkStep() {
    const r = await api.post('/api/products/import/preview', request()), c = r.counts, requestId = newRequestId();
    const warned = r.rows.filter(x => x.status !== 'error' && x.messages.length).length, ready = (c.new ?? 0) + (c.update ?? 0);
    const has = k => k in s.mapping, levels = s.data.fields.filter(f => f.key.startsWith('level:') && has(f.key));
    const table = dataTable({
      exportName: 'بررسی ورود کالا', rows: r.rows, empty: 'سطری در این گروه نیست.', columns: [
        { key: 'line', label: 'سطر', type: 'num' }, { key: 'status', label: 'نتیجه', type: 'badge', tones: STATUS },
        { key: 'messages', label: 'توضیح', render: x => h('div', { style: { minWidth: '200px' } }, x.messages.map(m => h('div', { class: m.level === 'error' ? 'neg' : null }, m.text))) },
        { key: 'code', label: 'کد', render: x => x.code || h('span', { class: 'muted' }, 'خودکار') }, { key: 'name', label: 'نام کالا', render: x => h('div', { style: { minWidth: '140px' } }, x.name) }, has('category') && { key: 'category', label: 'دسته' }, has('brand') && { key: 'brand', label: 'برند' }, has('model') && { key: 'model', label: 'مدل' }, has('unit') && { key: 'unit', label: 'واحد' },
        has('barcode') && { key: 'barcodes', label: 'بارکد', render: x => x.barcodes.join('، ') }, has('purchase_price') && { key: 'purchase_price', label: 'قیمت خرید', type: 'money' }, has('sale_price') && { key: 'sale_price', label: 'قیمت فروش', type: 'money' },
        ...levels.map(f => ({ key: f.key, label: f.label, type: 'money', render: x => fmt.money(x.levels[f.key]), exportValue: x => x.levels[f.key] })),
        has('stock') && { key: 'stock', label: 'موجودی', type: 'qty' }, has('expiry') && { key: 'expiry', label: 'انقضا', type: 'date' }],
    });
    const only = { all: r.rows, error: r.rows.filter(x => x.status === 'error'), warn: r.rows.filter(x => x.status !== 'error' && x.messages.length) };
    const filter = select([{ value: 'all', label: `همهٔ سطرها (${fmt.num(r.rows.length)})` }, { value: 'error', label: `سطرهای مشکل‌دار (${fmt.num(only.error.length)})` }, { value: 'warn', label: `سطرهای دارای هشدار (${fmt.num(only.warn.length)})` }], { value: 'all', onchange: e => table.setRows(only[e.target.value]) });
    if (only.error.length) { filter.value = 'error'; table.setRows(only.error); }
    const created = [['categories', 'دستهٔ جدید'], ['brands', 'برند جدید'], ['units', 'واحد جدید']].filter(([k]) => r.created[k].length);
    const go2 = button(`ثبت ${fmt.num(ready)} کالا`, { primary: true, icon: 'check', disabled: !ready, run: async () => {
      if (c.error && !await confirmBox(`${fmt.num(c.error)} سطر مشکل دارد و ثبت نمی‌شود. بقیه ثبت شود؟`, { okLabel: 'بقیه ثبت شود' })) return;
      const done = await api.post('/api/products/import', request(), { requestId });
      clearLookups();
      finish(done);
    } });
    show(2, h('div', { class: 'stats' }, statTile({ label: 'کالای جدید', value: fmt.num(c.new ?? 0), tone: 'ok' }), statTile({ label: 'به‌روز می‌شود', value: fmt.num(c.update ?? 0), tone: 'info' }), c.skip && statTile({ label: 'دست نمی‌خورد', value: fmt.num(c.skip) }), statTile({ label: 'دارای هشدار', value: fmt.num(warned), tone: warned ? 'warn' : '' }), statTile({ label: 'ثبت نمی‌شود', value: fmt.num(c.error ?? 0), tone: c.error ? 'bad' : '' })),
      created.length > 0 && card('این نام‌ها تازه ساخته می‌شود', h('dl', { class: 'kv' }, created.map(([k, label]) => [h('dt', label), h('dd', r.created[k].join('، '))])), h('p', { class: 'hint' }, 'اگر نامی فقط به خاطر غلط املایی تازه است، آن را در فایل درست کنید و دوباره بفرستید.')),
      h('div', { class: 'toolbar' }, go2, button('برگشت به ستون‌ها', { run: columnStep }), other()), h('div', { style: { maxWidth: '320px' } }, field('نمایش', filter)), table);
  }
  function finish({ counts, stock_lines }) {
    toast('فهرست کالا ثبت شد.');
    if (from) return from.done(`${fmt.num((counts.new ?? 0) + (counts.update ?? 0))} کالا ثبت شد${counts.error ? `، ${fmt.num(counts.error)} سطر کنار گذاشته شد` : ''}`);
    box.replaceChildren(card('فهرست کالا ثبت شد', h('ul', { class: 'stack', style: { gap: '4px' } }, h('li', `${fmt.num(counts.new ?? 0)} کالای جدید ثبت شد.`), counts.update && h('li', `${fmt.num(counts.update)} کالا به‌روز شد.`), stock_lines > 0 && h('li', `موجودی اولیهٔ ${fmt.num(stock_lines)} ردیف وارد انبار شد.`), counts.error && h('li', `${fmt.num(counts.error)} سطر به خاطر مشکل کنار گذاشته شد.`)),
      h('div', { class: 'toolbar', style: { marginBlockStart: '14px' } }, button('دیدن کالاها', { primary: true, onclick: () => go('#/products') }), button('فایل دیگر', { onclick: fileStep }))));
  }

  if (from) { el.append(steps, box); return load(from.file, from.sheet); }
  el.append(pageHead('ورود کالا از اکسل', { actions: [button('فایل چند برگه‌ای', { icon: 'excel', onclick: () => go('#/start') }), button('بازگشت به کالاها', { onclick: () => go('#/products') })] }), steps, box);
  fileStep();
}
