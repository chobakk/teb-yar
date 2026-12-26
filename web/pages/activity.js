import { h, api, fmt, button, badge, dataTable, filterBar, modal, pageHead, tabs, toast } from '../ui.js';

const ACTIONS = {
  login: 'ورود', logout: 'خروج', login_failed: 'ورود ناموفق', end_session: 'بیرون کردن کاربر', password: 'تغییر رمز', create: 'ثبت', edit: 'ویرایش', update: 'ویرایش', save: 'ثبت', void: 'ابطال', delete: 'حذف', activate: 'فعال کردن', deactivate: 'غیرفعال کردن',
  settings: 'تغییر تنظیمات', backup: 'پشتیبان‌گیری', restore: 'بازیابی', import: 'ورود از اکسل', return: 'مرجوعی', pay: 'پرداخت', allocate: 'تسویه', points: 'تغییر امتیاز', cancel: 'لغو', post: 'ثبت نهایی', reverse: 'برگشت سند', close: 'بستن دوره', reopen: 'باز کردن دوره', opening: 'سند افتتاحیه',
  open_shift: 'باز کردن شیفت', close_shift: 'بستن شیفت', reopen_shift: 'باز کردن دوباره شیفت', add_note: 'افزودن یادداشت', add_attachment: 'افزودن پیوست', delete_attachment: 'حذف پیوست', delete_note: 'حذف یادداشت', check_deposit: 'واگذاری چک به بانک', check_clear: 'وصول چک', check_bounce: 'برگشت چک', check_endorse: 'خرج کردن چک', check_undo: 'برگرداندن تغییر چک',
};
const ENTITIES = {
  user: 'کاربر', role: 'نقش', settings: 'تنظیمات', payment_method: 'روش پرداخت', loyalty: 'باشگاه مشتریان', branch: 'شعبه', warehouse: 'انبار', backup: 'پشتیبان', program: 'برنامه', product: 'کالا', customer: 'مشتری', supplier: 'تأمین‌کننده', customer_group: 'گروه مشتری',
  sale: 'فاکتور فروش', sale_return: 'مرجوعی فروش', purchase: 'فاکتور خرید', purchase_return: 'برگشت از خرید', purchase_order: 'سفارش خرید', receipt: 'دریافت', payment: 'پرداخت', check: 'چک', expense: 'هزینه', income: 'درآمد', expense_category: 'دسته هزینه و درآمد', fund_transfer: 'انتقال وجه',
  cashbox: 'صندوق', bank: 'حساب بانکی', shift: 'شیفت صندوق', party_adjustment: 'سند بدهکار/بستانکار', stock_document: 'سند انبار', stock_count: 'انبارگردانی', transfer: 'انتقال انبار', consignment: 'کالای امانی', journal: 'سند حسابداری', account: 'حساب', period: 'دوره مالی',
  product_categories: 'دسته کالا', brands: 'برند', units: 'واحد', price_levels: 'سطح قیمت', discount_rule: 'تخفیف خودکار', logo: 'لوگو', api_key: 'کلید اتصال',
};
const LINKS = { sale: 'sales', purchase: 'purchases', product: 'products', customer: 'customers', supplier: 'suppliers', check: 'checks' };
// Field → [Persian name, how to show it]
const FIELDS = {
  name: ['نام'], full_name: ['نام و نام خانوادگی'], username: ['نام کاربری'], phone: ['تلفن'], phone2: ['تلفن دوم'], address: ['نشانی'], branch_name: ['شعبه'], roles: ['نقش‌ها'], permissions: ['دسترسی‌ها'], active: ['فعال', 'bool'], code: ['کد'], number: ['شماره'], model: ['مدل'], description: ['شرح'], note: ['توضیح'], reason: ['دلیل'], info: ['توضیحات'],
  national_id: ['کد ملی / شناسه ملی'], economic_code: ['کد اقتصادی'], birth_date: ['تاریخ تولد', 'date'], contact_name: ['نام رابط'], bank_info: ['اطلاعات بانکی'], credit_limit: ['سقف نسیه', 'money'], payment_days: ['مهلت پرداخت (روز)', 'num'], is_vip: ['مشتری ویژه', 'bool'], points: ['امتیاز', 'num'],
  purchase_price: ['قیمت خرید', 'money'], sale_price: ['قیمت فروش', 'money'], price: ['قیمت', 'money'], unit_cost: ['بهای واحد', 'money'], cost: ['بهای تمام‌شده', 'money'], discount_rate: ['درصد تخفیف', 'percent'], tax_rate: ['نرخ مالیات', 'percent'], min_stock: ['حداقل موجودی', 'qty'], is_service: ['خدمت', 'bool'], track_serial: ['ثبت سریال', 'bool'], track_expiry: ['ثبت تاریخ انقضا', 'bool'],
  doc_date: ['تاریخ سند', 'date'], due_date: ['سررسید', 'date'], issue_date: ['تاریخ صدور', 'date'], expected_date: ['تاریخ تحویل', 'date'], expiry_date: ['تاریخ انقضا', 'date'], mfg_date: ['تاریخ تولید', 'date'], start_date: ['از تاریخ', 'date'], end_date: ['تا تاریخ', 'date'], from_date: ['از تاریخ', 'date'], to_date: ['تا تاریخ', 'date'], buy_qty: ['تعداد خرید', 'qty'], free_qty: ['تعداد رایگان', 'qty'], min_qty: ['حداقل تعداد', 'qty'], discount_rule: ['تخفیف خودکار'], lot_no: ['سری ساخت'], qty: ['تعداد پایه', 'qty'], unit_qty: ['تعداد', 'qty'], value: ['ارزش', 'money'],
  gross: ['مبلغ', 'money'], discount: ['تخفیف', 'money'], item_discount: ['تخفیف ردیف‌ها', 'money'], invoice_discount: ['تخفیف فاکتور', 'money'], tax: ['مالیات', 'money'], extra: ['هزینه اضافه', 'money'], freight: ['کرایه', 'money'], other_cost: ['هزینه‌های دیگر', 'money'], net: ['خالص', 'money'], total: ['جمع کل', 'money'], amount: ['مبلغ', 'money'], fee: ['کارمزد', 'money'], refund: ['بازپرداخت', 'money'], installment_fee: ['کارمزد اقساط', 'money'],
  debit: ['بدهکار', 'money'], credit: ['بستانکار', 'money'], opening_amount: ['موجودی اول شیفت', 'money'], expected_amount: ['مبلغ مورد انتظار', 'money'], counted_amount: ['مبلغ شمرده‌شده', 'money'], difference: ['اختلاف', 'money'], method: ['روش پرداخت', 'method'], tracking_no: ['شماره پیگیری'], status: ['وضعیت', 'status'], bank_name: ['بانک'], account_no: ['شماره حساب'], card_no: ['شماره کارت'], sheba: ['شبا'], has_pos: ['کارت‌خوان دارد', 'bool'], owner_name: ['صاحب چک'], sayad_id: ['شناسه صیاد'],
  supplier_name: ['تأمین‌کننده'], customer_name: ['مشتری'], product_name: ['کالا'], unit_name: ['واحد'], warehouse_name: ['انبار'], account_name: ['حساب'], supplier_invoice_no: ['شماره فاکتور تأمین‌کننده'], items: ['ردیف‌ها'], lines: ['ردیف‌ها'], payments: ['پرداخت‌ها'], installments: ['قسط‌ها'], barcodes: ['بارکدها'], prices: ['قیمت‌ها'], units: ['واحدهای دیگر'], path: ['فایل'], size: ['حجم (بایت)', 'num'], safety_copy: ['نسخه پیش از بازیابی'],
  shop_name: ['نام فروشگاه'], shop_phone: ['تلفن فروشگاه'], shop_address: ['نشانی فروشگاه'], shop_economic_code: ['کد اقتصادی فروشگاه'], logo_attachment_id: ['لوگو'], currency: ['واحد پول', 'choice'], decimals: ['نمایش اعشار تومان', 'bool'], date_format: ['شکل تاریخ', 'choice'], tax_enabled: ['مالیات', 'bool'], costing_method: ['روش بهای کالا', 'choice'], sale_number_format: ['الگوی شماره فروش'], purchase_number_format: ['الگوی شماره خرید'],
  price_edit_below_cost: ['فروش زیر قیمت خرید', 'choice'], cash_negative: ['منفی شدن صندوق', 'choice'], require_shift: ['فروش فقط با شیفت باز', 'bool'], session_minutes: ['مدت ورود (دقیقه)', 'num'], print_paper: ['کاغذ چاپ'], print_footer: ['متن پایین فاکتور'], late_fee_rate: ['جریمه دیرکرد', 'percent'], loyalty_enabled: ['باشگاه مشتریان', 'bool'], loyalty_rial_per_point: ['خرید برای هر امتیاز', 'money'], loyalty_point_value: ['ارزش هر امتیاز', 'money'],
  alert_check_days: ['هشدار چک (روز)', 'num'], alert_installment_days: ['هشدار قسط (روز)', 'num'], alert_expiry_days: ['هشدار انقضا (روز)', 'num'], stagnant_days: ['کالای راکد (روز)', 'num'], backup_auto: ['پشتیبان خودکار', 'bool'], backup_keep: ['تعداد پشتیبان خودکار', 'num'], backup_dir: ['پوشه پشتیبان'], backup_dir2: ['پوشه دوم پشتیبان'], update_auto_check: ['بررسی خودکار نسخه', 'bool'], update_token: ['توکن به‌روزرسانی'], checklist_hidden: ['پنهان کردن فهرست شروع کار', 'bool'],
};
const CHOICES = { toman: 'تومان', rial: 'ریال', jalali: '1405/10/05', jalali_text: '5 دی 1405', average: 'میانگین موزون', fifo: 'اولین ورودی، اولین خروجی', allow: 'اجازه دارد', warn: 'هشدار', block: 'اجازه ندارد' };
const STATUS = { draft: 'پیش‌نویس', posted: 'ثبت‌شده', void: 'باطل', open: 'باز', partial: 'ناقص', received: 'تحویل‌شده', cancelled: 'لغوشده', deposited: 'در بانک', cleared: 'وصول شد', bounced: 'برگشتی', endorsed: 'خرج‌شده', closed: 'بسته', paid: 'پرداخت‌شده' };
const METHODS = { cash: 'نقد', card: 'کارت‌خوان', transfer: 'انتقال بانکی', check: 'چک' };
const SHOW = { bool: v => v === true || Number(v) === 1 ? 'بله' : 'خیر', choice: v => CHOICES[v] ?? v, status: v => STATUS[v] ?? v, method: v => METHODS[v] ?? v, money: v => fmt.money(v, { unit: true }) };

const empty = v => v === null || v === undefined || v === '' || (Array.isArray(v) && !v.length);
// Internal columns say nothing to the reader.
const internal = k => /(^|_)id$|^(id|search|version|created_at|updated_at|image_id|seq|line_no|sort|snapshot|password_hash)$|_ids$/.test(k) && k !== 'logo_attachment_id' && k !== 'national_id' && k !== 'sayad_id';
const label = k => FIELDS[k]?.[0] ?? h('span', { class: 'ltr muted' }, k);
function text(k, v) {
  if (empty(v)) return '—';
  if (Array.isArray(v)) return h('ol', { style: { listStyle: 'decimal', paddingInlineStart: '18px' } }, v.map(x => h('li', x && typeof x === 'object' ? summary(x) : String(x))));
  if (typeof v === 'object') return summary(v);
  const kind = FIELDS[k]?.[1];
  return (SHOW[kind] ?? fmt[kind])?.(v) || h('span', { dir: 'auto', style: { unicodeBidi: 'isolate' } }, String(v)); // a path or code keeps its own direction
}
const summary = o => { const list = Object.entries(o).filter(([k, v]) => !internal(k) && !empty(v) && v !== 0 && FIELDS[k]); return list.map(([k, v], i) => [i ? '، ' : '', label(k), ': ', text(k, v)]); };

function difference(before, after) {
  const both = before && after, keys = Object.keys({ ...(both ? after : before ?? after) }).filter(k => !internal(k));
  const shown = keys.filter(k => both ? JSON.stringify(before[k] ?? '') !== JSON.stringify(after[k] ?? '') : !empty((before ?? after)[k]));
  if (!shown.length) return h('p', { class: 'hint' }, 'جزئیات بیشتری برای نشان دادن نیست.');
  const heads = both ? ['قبل', 'بعد'] : [before ? 'پیش از این کار' : 'ثبت‌شده'];
  return h('div', { class: 'table-wrap' }, h('table', { class: 'data' }, h('thead', h('tr', h('th', 'مشخصه'), heads.map(t => h('th', t)))),
    h('tbody', shown.map(k => h('tr', h('td', label(k)), (both ? [before, after] : [before ?? after]).map(o => h('td', { style: { overflowWrap: 'anywhere' } }, text(k, o[k]))))))));
}

async function detail(row) {
  const r = await api.get(`/api/audit/${row.id}`), link = LINKS[r.entity] && r.entity_id && r.action !== 'delete';
  const d = modal({ title: r.summary || ACTIONS[r.action] || r.action, width: 720, body: [
    h('dl', { class: 'kv' }, h('dt', 'زمان'), h('dd', fmt.dateTime(r.at)), h('dt', 'کاربر'), h('dd', r.user_name), h('dt', 'کار'), h('dd', `${ACTIONS[r.action] ?? r.action}${r.entity ? ` · ${ENTITIES[r.entity] ?? r.entity}` : ''}`), h('dt', 'رایانه'), h('dd', h('span', { class: 'ltr' }, [r.ip, r.device].filter(Boolean).join(' · ') || '—'))),
    r.before || r.after ? difference(r.before, r.after) : null,
    link && h('p', h('a', { href: `#/${LINKS[r.entity]}/${r.entity_id}`, onclick: () => d.close() }, `باز کردن ${ENTITIES[r.entity]}`))], actions: [{ label: 'بستن' }] });
}

export default {
  title: 'تاریخچه فعالیت‌ها',
  async render(el, { query }) {
    const names = await api.get('/api/audit/filters');
    const options = (list, map) => list.map(x => ({ value: x.v, label: map[x.v] ?? x.v })).sort((a, b) => a.label.localeCompare(b.label, 'fa'));
    const userField = { name: 'user_id', label: 'کاربر', type: 'select', options: names.users };
    const range = value => ({ name: 'range', label: 'زمان', type: 'daterange', value });
    /** A filter bar above a table that reads its values. */
    function list(fields, table) {
      let t;
      const bar = filterBar(fields, () => t.reload());
      t = dataTable({ ...table, load: p => { const { range: r, ...v } = bar.values(); return api.get(table.url, { ...p, ...v, ...r, ...table.params }); } });
      return h('div', bar, t);
    }
    const device = r => h('span', { class: 'ltr', title: r.device }, (r.device ?? '').split(' / ')[0]);

    const audit = () => list([
      { name: 'q', label: 'جستجو', placeholder: 'نام، شماره یا شرح' }, userField,
      { name: 'action', label: 'کار', type: 'select', options: options(names.action, ACTIONS) }, { name: 'entity', label: 'بخش', type: 'select', options: options(names.entity, ENTITIES) }, range('month'),
    ], { title: 'فعالیت‌ها', url: '/api/audit', onrow: detail, empty: 'با این فیلترها کاری ثبت نشده است.', columns: [
      { key: 'at', label: 'زمان', type: 'datetime' }, { key: 'user_name', label: 'کاربر' }, { key: 'action', label: 'کار', render: r => ACTIONS[r.action] ?? r.action },
      { key: 'entity', label: 'بخش', render: r => ENTITIES[r.entity] ?? r.entity }, { key: 'summary', label: 'شرح' }],
    actions: [{ label: 'جزئیات', icon: 'eye', run: detail }] });

    const logins = () => list([userField, range('month')], { title: 'ورود و خروج', url: '/api/audit', params: { kind: 'session' }, empty: 'در این بازه ورودی ثبت نشده است.', columns: [
      { key: 'at', label: 'زمان', type: 'datetime' }, { key: 'user_name', label: 'کاربر', render: r => r.action === 'login_failed' && !r.entity_id ? '—' : r.user_name },
      { key: 'action', label: 'رویداد', type: 'badge', render: r => badge(ACTIONS[r.action], { login: 'ok', login_failed: 'bad', end_session: 'warn' }[r.action]) },
      { key: 'summary', label: 'شرح' }, { key: 'device', label: 'رایانه', render: device }] });

    const LEVELS = { error: ['خطا', 'bad'], warn: ['هشدار', 'warn'], info: ['اطلاع', 'info'] };
    const copy = async (rows, done) => { await navigator.clipboard.writeText(rows.map(r => `${r.at} [${r.level}] ${r.source}\n${r.message}`).join('\n\n')); toast(done); };
    const system = () => {
      const box = list([{ name: 'q', label: 'جستجو', dir: 'ltr' }, { name: 'level', label: 'نوع', type: 'select', options: Object.entries(LEVELS).map(([value, [label]]) => ({ value, label })) }, range('all')], {
        title: 'گزارش سیستم', url: '/api/logs', empty: 'خطایی ثبت نشده است.', toolbar: [button('کپی همه این صفحه', { icon: 'copy', run: () => copy(box.querySelector('.table').rows, 'متن کپی شد؛ برای پشتیبانی بفرستید.') })],
        onrow: r => modal({ title: LEVELS[r.level]?.[0] ?? r.level, width: 760, body: [h('p', { class: 'hint' }, fmt.dateTime(r.at), ' · ', h('span', { class: 'ltr' }, r.source)), h('pre', { class: 'ltr', style: { margin: 0, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', textAlign: 'left', fontSize: '12.5px' } }, r.message)], actions: [{ label: 'کپی متن', icon: 'copy', primary: true, run: () => copy([r], 'متن کپی شد.') }, { label: 'بستن' }] }),
        columns: [{ key: 'at', label: 'زمان', type: 'datetime' }, { key: 'level', label: 'نوع', type: 'badge', tones: LEVELS }, { key: 'source', label: 'محل', render: r => h('span', { class: 'ltr' }, r.source) },
          { key: 'message', label: 'متن', render: r => h('span', { class: 'ltr' }, r.message.length > 120 ? `${r.message.slice(0, 120)}…` : r.message), exportValue: r => r.message }] });
      return h('div', h('p', { class: 'hint', style: { marginBlockEnd: '10px' } }, 'پیام‌های فنی برنامه برای پشتیبانی. اگر مشکلی دیدید، متن را کپی کنید و بفرستید.'), box);
    };
    el.append(pageHead('تاریخچه فعالیت‌ها', { sub: 'هر کاری که در برنامه انجام می‌شود اینجا می‌ماند و پاک نمی‌شود.' }),
      tabs([{ key: 'audit', label: 'فعالیت‌ها', render: audit }, { key: 'logins', label: 'ورود و خروج', render: logins }, { key: 'system', label: 'گزارش سیستم', render: system }], { value: query.tab ?? 'audit' }));
  },
};
