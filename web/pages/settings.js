import { can, h, api, icon, button, field, busy, card, checkbox, clearLookups, applySettings, dataTable, form, go, logoUrl, lookup, modal, newRequestId, pageHead, letterhead, plainTable, printHeader, printHTML, scanLimits, tabs, textInput, toast } from '../ui.js';
import { PRINT_DEFAULTS } from '../print/sales.js';

// How a stored text becomes the value of an input and back.
const READ = { checkbox: v => v === '1', money: v => v === '' ? null : Number(v), percent: v => v === '' ? null : Number(v), number: v => v === '' ? null : Number(v) };
const wire = v => v === true ? '1' : v === false ? '0' : v === null || v === undefined ? '' : String(v);

const STEPS = {
  shop: ['تلفن و نشانی فروشگاه را بنویسید', '#/settings?tab=shop'], logo: ['لوگوی فروشگاه را انتخاب کنید', '#/settings?tab=shop'],
  tax: ['وضعیت مالیات را مشخص و ذخیره کنید', '#/settings?tab=sales'], bank: ['حساب بانکی یا کارت‌خوان را تعریف کنید', '#/funds'],
  users: ['برای همکاران خود کاربر بسازید', '#/users'], backup: ['پوشه دوم پشتیبان را انتخاب کنید', '#/backup'],
};

export default {
  title: 'تنظیمات',
  async render(el, { query }) {
    let { settings, costing_locked: locked, checklist } = await api.get('/api/settings');
    const steps = h('div');
    const timers = new Set();

    function refresh(out) {
      settings = out.settings; checklist = out.checklist;
      applySettings(settings);
      drawSteps();
    }
    const save = async values => refresh(await api.put('/api/settings', Object.fromEntries(Object.entries(values).map(([k, v]) => [k, wire(v)]))));

    function drawSteps() {
      steps.replaceChildren(...(checklist.length ? [h('section', { class: 'card', style: { marginBlockEnd: '16px', background: 'var(--soft)' } },
        h('div', { class: 'table-head' }, h('h2', `شروع کار: ${checklist.filter(s => s.done).length} از ${checklist.length} انجام شده`),
          h('div', { class: 'table-tools' }, button('دیگر نشان نده', { ghost: true, run: () => save({ checklist_hidden: true }) }))),
        h('ul', { class: 'cols', style: { '--min': '270px', gap: '6px 16px' } }, checklist.map(s => h('li', { style: { display: 'flex', gap: '8px', alignItems: 'center' } },
          s.done ? h('span', { style: { color: 'var(--ok)' } }, icon('check')) : h('span', { class: 'muted' }, icon('arrow-left')),
          s.done ? h('span', { class: 'muted' }, STEPS[s.key][0], h('span', { class: 'sr-only' }, ' (انجام شد)')) : h('a', { href: STEPS[s.key][1], onclick: e => { e.preventDefault(); go(STEPS[s.key][1]); } }, STEPS[s.key][0])))))] : []));
    }

    /** One card with its own save button; fields named as the settings they edit. */
    function section(title, fields, { intro, extra, readonly } = {}) {
      const f = form(fields.map(x => ({ ...x, value: (READ[x.type] ?? (v => v))(settings[x.name] ?? '') })));
      const btn = button('ذخیره', { primary: true, run: async () => { if (!f.validate()) return; await save(f.values()); toast('تنظیمات ذخیره شد.'); } });
      f.addEventListener('formsubmit', () => btn.click());
      return card(title, h('div', { class: 'stack' }, intro && h('p', { class: 'hint' }, intro), f, extra, !readonly && h('div', btn)));
    }

    // ---------- shop ----------
    /** Picture with buttons to change it. .value: id of the image, or null. save(id) runs before a change is shown; what: whose picture stands there when there is none. */
    function logoInput(save, what) {
      let value = null;
      const img = h('img', { alt: 'لوگو', style: { maxWidth: '180px', maxHeight: '110px', objectFit: 'contain' } });
      const file = h('input', { type: 'file', accept: 'image/*', hidden: true });
      const set = async id => { await save?.(id); value = id; await draw(); };
      const remove = button('حذف لوگو', { icon: 'trash', danger: true, run: () => set(null) });
      const pick = button('انتخاب تصویر', { icon: 'upload', onclick: () => file.click() }), none = h('p', { class: 'hint' }, what);
      const draw = async () => { remove.hidden = !value; none.hidden = !!value; img.src = await logoUrl(value ?? undefined); };
      file.addEventListener('change', () => busy(pick, async () => {
        const f = file.files[0];
        file.value = '';
        if (f) await set((await api.upload('/api/attachments', f, { owner_type: 'logo', owner_id: 1 })).id);
      }));
      const el = h('div', { class: 'stack', style: { gap: '8px' } }, img, none, h('div', { class: 'toolbar' }, pick, file, remove));
      Object.defineProperty(el, 'value', { get: () => value, set: v => { value = Number(v) || null; draw(); } });
      el.value = null;
      return el;
    }
    function logoCard() {
      const input = logoInput(async id => { await save({ logo_attachment_id: id }); toast(id ? 'لوگو ذخیره شد.' : 'لوگوی برنامه جای لوگوی شما آمد.'); });
      input.value = settings.logo_attachment_id;
      return card('لوگو', h('div', { class: 'stack' }, h('p', { class: 'hint' }, 'بالای فاکتورها و گزارش‌های چاپی دیده می‌شود. تصویر PNG یا JPG با زمینه سفید بهتر است.'), input));
    }
    const shopTab = () => h('div', { class: 'stack' }, section('مشخصات فروشگاه', [
      { name: 'shop_name', label: 'نام فروشگاه', required: true }, { name: 'shop_phone', label: 'تلفن', dir: 'ltr' },
      { name: 'shop_address', label: 'نشانی', type: 'textarea', rows: 2, span: 'full' }, { name: 'shop_economic_code', label: 'کد اقتصادی / شناسه ملی', dir: 'ltr' },
    ], { intro: 'این مشخصات روی فاکتورها چاپ می‌شود، مگر شعبه‌ای در برگه «شعبه و انبار» مشخصات خودش را داشته باشد.' }), logoCard(), section('واحد پول', [
      { name: 'currency', label: 'نمایش مبلغ‌ها به', type: 'select', required: true, options: [{ value: 'toman', label: 'تومان' }, { value: 'rial', label: 'ریال' }] },
      { name: 'date_format', label: 'شکل تاریخ', type: 'select', required: true, options: [{ value: 'jalali', label: '1405/10/05' }, { value: 'jalali_text', label: '5 دی 1405' }] },
      { name: 'decimals', label: 'یک ریال آخر هم با اعشار تومان دیده شود', type: 'checkbox', visible: v => v.currency === 'toman' },
    ], { intro: 'با تغییر واحد پول، مبلغ سندهای قبلی عوض نمی‌شود؛ فقط شکل نمایش آن‌ها تغییر می‌کند.' }));

    // ---------- sale and tax ----------
    const salesTab = () => h('div', { class: 'stack' }, section('مالیات بر ارزش افزوده', [
      { name: 'tax_enabled', label: 'فروشگاه من مالیات بر ارزش افزوده می‌گیرد', type: 'checkbox', span: 'full' },
      { name: 'tax_rate', label: 'نرخ مالیات', type: 'percent', required: true, visible: v => v.tax_enabled },
    ], { intro: 'روی فاکتورهای جدید اثر دارد. برای هر کالا می‌توانید نرخ جداگانه بگذارید.' }), section('قیمت و پول', [
      { name: 'price_edit_below_cost', label: 'فروش زیر قیمت خرید', type: 'select', required: true, options: [{ value: 'warn', label: 'هشدار بده ولی اجازه بده' }, { value: 'block', label: 'اجازه نده' }, { value: 'allow', label: 'بدون هشدار اجازه بده' }] },
      { name: 'cash_negative', label: 'پرداخت بیشتر از موجودی صندوق', type: 'select', required: true, options: [{ value: 'block', label: 'اجازه نده' }, { value: 'allow', label: 'اجازه بده' }] },
      { name: 'require_shift', label: 'فروش فقط با شیفت بازِ صندوق ممکن باشد', type: 'checkbox' },
      { name: 'late_fee_rate', label: 'جریمه دیرکرد قسط', type: 'percent', required: true, hint: 'درصد از مانده قسط برای هر روز تأخیر؛ صفر یعنی بدون جریمه' },
    ], { intro: 'سقف خرید نسیه هر مشتری در صفحه همان مشتری تعیین می‌شود.' }), section('باشگاه مشتریان', [
      { name: 'loyalty_enabled', label: 'به مشتری‌ها برای خرید امتیاز داده شود', type: 'checkbox', span: 'full' },
      { name: 'loyalty_rial_per_point', label: 'هر امتیاز برای چه مبلغ خرید', type: 'money', required: true, visible: v => v.loyalty_enabled },
      { name: 'loyalty_point_value', label: 'ارزش هر امتیاز هنگام خرج کردن', type: 'money', required: true, visible: v => v.loyalty_enabled },
    ]), section('بهای تمام‌شده کالا', [
      { name: 'costing_method', label: 'روش محاسبه', type: 'select', required: true, disabled: locked, options: [{ value: 'average', label: 'میانگین موزون' }, { value: 'fifo', label: 'اولین ورودی، اولین خروجی (FIFO)' }],
        hint: locked ? 'قفل است: بعد از ثبت اولین ورود یا خروج کالا عوض نمی‌شود، چون سود همه فروش‌های قبلی با همین روش حساب شده است.' : 'فقط تا پیش از ثبت اولین ورود کالا قابل تغییر است. اگر مطمئن نیستید، میانگین موزون را نگه دارید.' },
    ], { readonly: locked }));

    // ---------- numbers and print ----------
    function numberField(doc, name) {
      const input = h('input', { class: 'input', type: 'text', dir: 'ltr', autocomplete: 'off', value: settings[name] }), out = h('p', { class: 'hint', 'aria-live': 'polite' });
      let timer, seq = 0;
      const show = async () => {
        const me = ++seq, r = await api.get('/api/settings/number-preview', { doc, pattern: input.value }).catch(e => ({ error: e.message }));
        if (me !== seq) return;
        out.classList.toggle('neg', !!r.error);
        out.replaceChildren(...(r.error ? [r.error] : ['شماره بعدی: ', h('strong', { class: 'ltr' }, r.number)]));
      };
      input.addEventListener('input', () => { clearTimeout(timer); timers.delete(timer); timer = setTimeout(show, 250); timers.add(timer); });
      show();
      const box = h('div', input, out);
      Object.defineProperty(box, 'value', { get: () => input.value, set: v => { input.value = v; show(); } });
      return box;
    }
    const PRINT_PARTS = { logo: 'لوگو', address: 'نشانی خریدار', codes: 'کد کالا', seller: 'نام فروشنده', payments: 'پرداخت‌ها', balance: 'مانده حساب مشتری', words: 'مبلغ به حروف', signature: 'جای امضا', note: 'توضیحات' };
    function printParts() {
      let on = { ...PRINT_DEFAULTS };
      const boxes = Object.entries(PRINT_PARTS).map(([key, label]) => { const b = checkbox(label, { onchange: () => { on[key] = b.checked; } }); b.key = key; return b; });
      const el = h('div', { style: { display: 'flex', flexWrap: 'wrap', gap: '8px 18px' } }, boxes);
      Object.defineProperty(el, 'value', { get: () => JSON.stringify(on), set: v => { try { on = { ...PRINT_DEFAULTS, ...JSON.parse(v || '{}') }; } catch { /* keep the defaults */ } for (const b of boxes) b.checked = on[b.key]; } });
      el.value = '';
      return el;
    }
    const printTab = () => h('div', { class: 'stack' }, section('شماره فاکتور', [
      { name: 'sale_number_format', label: 'الگوی شماره فروش', type: 'custom', required: true, input: numberField('sale', 'sale_number_format') },
      { name: 'purchase_number_format', label: 'الگوی شماره خرید', type: 'custom', required: true, input: numberField('purchase', 'purchase_number_format') },
    ], { extra: h('div', { class: 'hint' }, 'می‌توانید این‌ها را کنار هم بگذارید: ',
      [['{seq}', 'شماره پشت سر هم'], ['{seq:5}', 'همان شماره با 5 رقم'], ['{yyyy}', 'سال'], ['{yy}', 'دو رقم سال'], ['{mm}', 'ماه']].map(([code, text], i) => [i ? '، ' : '', h('code', { class: 'ltr' }, code), ` ${text}`]),
      '. اگر سال یا ماه در الگو باشد، شماره‌ها در هر سال یا ماه از 1 شروع می‌شوند.') }), section('چاپ فاکتور', [
      { name: 'print_paper', label: 'اندازه کاغذ', type: 'select', required: true, options: [{ value: 'a4', label: 'A4' }, { value: 'a5', label: 'A5' }, { value: 'thermal80', label: 'فیش‌پرینتر 80 میلی‌متر' }, { value: 'thermal58', label: 'فیش‌پرینتر 58 میلی‌متر' }] },
      { name: 'print_template', label: 'قالب فاکتور', type: 'select', required: true, options: [{ value: 'classic', label: 'کلاسیک' }, { value: 'modern', label: 'رنگی' }, { value: 'simple', label: 'ساده' }] },
      { name: 'print_options', label: 'چه چیزهایی چاپ شود؟', type: 'custom', span: 'full', input: printParts() },
      { name: 'print_footer', label: 'متن پایین فاکتور', type: 'textarea', span: 'full' },
    ]));

    // ---------- printer, cash drawer, scanner ----------
    const testPage = async () => printHTML({ title: 'صفحه آزمایشی', body: h('div', { class: 'stack' }, printHeader(await letterhead()), h('p', 'اگر این نوشته‌ها خوانا و خط زیر کامل است، چاپگر و اندازه کاغذ درست است.'),
      h('div', { style: { borderBlockStart: '1px solid #000' } }), plainTable([{ label: 'کالا' }, { label: 'تعداد', type: 'num' }, { label: 'قیمت', type: 'money' }], [['دستگاه فشارسنج', 1, 12500000], ['دستکش معاینه', 3, 1800000]])) });
    /** Shows what the scanner sent and how fast, whatever the speed setting is. */
    function scanTest() {
      const out = h('p', { 'aria-live': 'polite' }), input = textInput({ dir: 'ltr', autocomplete: 'off', 'data-noscan': '' });
      let times = [];
      input.addEventListener('keydown', e => {
        if (e.key === 'Shift') return;
        if (e.key !== 'Enter' && e.key !== 'Tab') { if (!input.value) times = []; times.push(e.timeStamp); return; }
        if (!input.value) return;
        e.preventDefault(); e.stopPropagation();
        times.push(e.timeStamp);
        const gaps = times.slice(1).map((t, i) => t - times[i]), average = gaps.reduce((a, b) => a + b, 0) / gaps.length, code = input.value, limits = scanLimits();
        const good = code.length >= 4 && average <= limits.average && Math.max(...gaps) <= limits.pause;
        out.replaceChildren(h('strong', { class: 'ltr' }, code), ` خوانده شد، هر نویسه ${Math.round(average)} هزارم ثانیه. `, good ? 'بارکدخوان درست کار می‌کند.'
          : code.length < 4 ? 'بارکد باید دست‌کم 4 نویسه داشته باشد.' : settings.scan_slow === '1' ? 'این سرعت به تایپ دستی می‌ماند. بارکدخوان را نزدیک‌تر بیاورید یا با سیم وصل کنید.' : 'برای این بارکدخوان، گزینه بالا را روشن و ذخیره کنید.');
        input.value = ''; times = [];
      });
      return h('div', field('آزمایش بارکدخوان', input, { hint: 'اینجا کلیک کنید و یک بارکد بخوانید. اگر چیزی پایین این کادر نیامد، در دفترچه بارکدخوان فرستادن Enter بعد از بارکد را روشن کنید.' }), out);
    }
    async function devicesTab(panel) {
      const names = await api.get('/api/settings/printers'), now = settings.drawer_printer;
      const options = [...new Set([...names, now])].filter(Boolean).map(n => ({ value: n, label: names.includes(n) ? n : `${n} (الان نصب نیست)` }));
      const drawer = section('کشوی پول', [{ name: 'drawer_printer', label: 'کشو به کدام چاپگر وصل است؟', type: 'select', placeholder: 'کشوی پول ندارم', options }], {
        intro: 'کشو با کابل به فیش‌پرینتر وصل می‌شود. با هر دریافت یا پرداخت نقدی خودش باز می‌شود.',
        extra: h('div', button('باز کردن آزمایشی کشو', { run: async () => {
          const printer = drawer.querySelector('select').value;
          if (!printer) { toast('اول چاپگر را انتخاب کنید.', 'info'); return; }
          await api.post('/api/settings/test-drawer', { printer }); toast('فرمان باز شدن فرستاده شد.');
        } })) });
      panel.append(h('div', { class: 'stack' },
        card('چاپگر', h('div', { class: 'stack' }, h('p', { class: 'hint' }, names.length ? ['چاپگرهای این رایانه: ', names.join('، ')] : 'چاپگری در ویندوز پیدا نشد.'),
          h('p', 'چاپگر را در پنجره چاپ انتخاب می‌کنید و دفعه بعد همان انتخاب می‌ماند. اندازه کاغذ در برگه «شماره و چاپ» است.'), h('div', button('چاپ صفحه آزمایشی', { icon: 'print', run: testPage })))),
        drawer, section('بارکدخوان', [{ name: 'scan_slow', label: 'بارکدخوان من بی‌سیم یا کند است', type: 'checkbox', span: 'full' }], { extra: scanTest() })));
    }

    // ---------- alerts and security ----------
    const alertsTab = () => h('div', { class: 'stack' }, section('هشدارها', [
      { name: 'alert_check_days', label: 'چند روز مانده به سررسید چک', type: 'number', required: true }, { name: 'alert_installment_days', label: 'چند روز مانده به سررسید قسط', type: 'number', required: true },
      { name: 'alert_expiry_days', label: 'چند روز مانده به تاریخ انقضا', type: 'number', required: true }, { name: 'stagnant_days', label: 'کالا بعد از چند روز بدون فروش راکد است', type: 'number', required: true },
    ]), section('امنیت', [
      { name: 'session_minutes', label: 'بعد از چند دقیقه بی‌کاری دوباره رمز بپرسد', type: 'number', required: true, hint: '720 دقیقه یعنی 12 ساعت' },
    ]));

    // ---------- branches, warehouses ----------
    function placeForm(title, path, row, fields, intro) {
      const requestId = newRequestId(), f = form(fields.map(x => ({ ...x, value: row?.[x.name] ?? x.value })));
      modal({ title: row ? `ویرایش ${row.name}` : title, body: h('div', { class: 'stack' }, intro && h('p', { class: 'hint' }, intro), f), actions: [{ label: 'ذخیره', primary: true, run: async close => {
        if (!f.validate()) return;
        const body = { ...f.values(), active: row ? !!row.active : true };
        if (row) await api.put(`/api/settings/${path}/${row.id}`, body, { requestId }); else await api.post(`/api/settings/${path}`, body, { requestId });
        close(); toast('ذخیره شد.'); placesChanged();
      } }, { label: 'انصراف' }] });
    }
    let branchTable, warehouseTable;
    const placesChanged = () => { clearLookups('branches'); clearLookups('warehouses'); branchTable.reload(); warehouseTable.reload(); };
    const toggle = (path, on) => ({ label: on ? 'فعال کردن' : 'غیرفعال کردن', icon: on ? 'check' : 'ban', danger: !on, show: r => !!r.active !== on, run: async r => {
      await api.put(`/api/settings/${path}/${r.id}`, { ...r, active: on });
      toast(on ? 'فعال شد.' : 'غیرفعال شد.'); placesChanged();
    } });
    const status = { key: 'active', label: 'وضعیت', type: 'badge', tones: { 1: ['فعال', 'ok'], 0: ['غیرفعال', 'muted'] } };
    function placesTab() {
      const editBranch = r => placeForm('شعبه جدید', 'branches', r, [{ name: 'name', label: 'نام شعبه', required: true }, { name: 'phone', label: 'تلفن', dir: 'ltr' }, { name: 'address', label: 'نشانی', type: 'textarea', rows: 2, span: 'full' },
        { name: 'shop_name', label: 'نام فروشگاه در چاپ' }, { name: 'economic_code', label: 'کد اقتصادی / شناسه ملی', dir: 'ltr' }, { name: 'print_footer', label: 'متن پایین فاکتور', type: 'textarea', rows: 2, span: 'full' },
        { name: 'logo_attachment_id', label: 'لوگوی شعبه', type: 'custom', span: 'full', input: logoInput(null, 'این شعبه لوگوی جدا ندارد و لوگوی فروشگاه چاپ می‌شود.') }],
      'این مشخصات روی فاکتورها و رسیدهای همین شعبه چاپ می‌شود. هر کدام خالی باشد، مشخصات فروشگاه از برگه «فروشگاه» به جای آن می‌آید.');
      const editWarehouse = async r => { const list = await lookup('branches'); placeForm('انبار جدید', 'warehouses', r, [{ name: 'name', label: 'نام انبار', required: true }, { name: 'branch_id', label: 'شعبه', type: 'select', required: true, options: list, value: list[0]?.id }, { name: 'address', label: 'نشانی', type: 'textarea', rows: 2, span: 'full' }]); };
      branchTable = dataTable({ title: 'شعبه‌ها', load: () => api.get('/api/settings/branches'), onrow: editBranch, toolbar: [button('شعبه جدید', { icon: 'plus', onclick: () => editBranch() })],
        columns: [{ key: 'name', label: 'نام' }, { key: 'phone', label: 'تلفن', render: r => h('span', { class: 'ltr' }, r.phone) }, { key: 'warehouses', label: 'انبار فعال', type: 'num' }, status],
        actions: [{ label: 'ویرایش', icon: 'edit', run: editBranch }, toggle('branches', false), toggle('branches', true)] });
      warehouseTable = dataTable({ title: 'انبارها', load: () => api.get('/api/settings/warehouses'), onrow: editWarehouse, toolbar: [button('انبار جدید', { icon: 'plus', run: () => editWarehouse() })],
        columns: [{ key: 'name', label: 'نام' }, { key: 'branch_name', label: 'شعبه' }, { key: 'products', label: 'کالای موجود', type: 'num' }, status],
        actions: [{ label: 'ویرایش', icon: 'edit', run: editWarehouse }, toggle('warehouses', false), toggle('warehouses', true)] });
      return h('div', { class: 'stack' }, h('p', { class: 'hint' }, 'هر شعبه برای خرید و فروش دست‌کم یک انبار و یک صندوق لازم دارد. صندوق را در ', h('a', { href: '#/funds' }, 'صندوق‌ها و بانک‌ها'), ' بسازید.'), branchTable, warehouseTable);
    }

    // ---------- payment methods ----------
    async function methodsTab(panel) {
      const rows = await api.get('/api/settings/payment-methods');
      panel.append(card('روش‌های پرداخت', h('p', { class: 'hint' }, 'روشی که خاموش باشد، در فاکتور و دریافت و پرداخت جدید نشان داده نمی‌شود.'), h('div', { style: { display: 'grid' } }, rows.map(m => {
        const box = checkbox(m.name, { checked: !!m.active });
        box.addEventListener('change', () => busy(box.control, async () => {
          try { await api.put(`/api/settings/payment-methods/${m.key}`, { active: box.checked }); clearLookups('payment_methods'); toast('ذخیره شد.'); } catch (e) { box.checked = !box.checked; throw e; }
        }));
        return box;
      }))));
    }

    drawSteps();
    el.append(pageHead('تنظیمات'), steps, tabs([
      { key: 'shop', label: 'فروشگاه', render: shopTab }, { key: 'sales', label: 'فروش و مالیات', render: salesTab }, { key: 'print', label: 'شماره و چاپ', render: printTab }, { key: 'devices', label: 'چاپگر و بارکدخوان', render: devicesTab },
      { key: 'methods', label: 'روش‌های پرداخت', render: methodsTab }, can('branches.manage') && { key: 'places', label: 'شعبه و انبار', render: placesTab }, { key: 'alerts', label: 'هشدار و امنیت', render: alertsTab },
    ].filter(Boolean), { value: query.tab ?? 'shop' }));
    return () => timers.forEach(clearTimeout);
  },
};
