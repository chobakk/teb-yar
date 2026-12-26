// Discount rules: percent, fixed amount or "buy some, get some free". The server applies them while an invoice is worked out.
import { api, badge, button, can, confirmBox, dataTable, fmt, form, go, h, jalali, lookup, modal, pageHead, searchProducts, toast, newRequestId } from '../../ui.js';
import { categoryOptions } from './common.js';

const PATH = '/api/discount-rules';
const what = r => r.kind === 'percent' ? fmt.percent(r.discount_rate) : r.kind === 'amount' ? `${fmt.money(r.amount, { unit: true })} از هر واحد` : `${fmt.qty(r.buy_qty)} تا بخر، ${fmt.qty(r.free_qty)} تا رایگان`;
const target = r => r.product_id ? r.product_name : r.brand_id ? `برند ${r.brand_name}` : r.category_id ? `دستهٔ ${r.category_name}` : 'همهٔ کالاها';
const period = r => r.from_date || r.to_date ? [r.from_date && `از ${fmt.date(r.from_date)}`, r.to_date && `تا ${fmt.date(r.to_date)}`].filter(Boolean).join(' ') : 'همیشه';
const state = r => !r.active ? ['خاموش', 'muted'] : r.to_date && r.to_date < jalali.today() ? ['تمام‌شده', 'muted'] : r.from_date > jalali.today() ? ['هنوز شروع نشده', 'info'] : ['فعال', 'ok'];

export function renderDiscounts(el) {
  const done = text => { toast(text); table.reload({ keepPage: true }); };
  const table = dataTable({
    exportName: 'تخفیف‌های خودکار', load: () => api.get(PATH), pageSize: 200, onrow: r => edit(r), rowClass: r => state(r)[1] === 'muted' ? 'muted' : '',
    empty: 'هنوز تخفیفی تعریف نکرده‌اید. تخفیف خودکار، در فاکتور خودش حساب می‌شود.',
    columns: [
      { key: 'name', label: 'نام', render: r => h('span', { class: 'strong' }, r.name) },
      { key: 'kind', label: 'تخفیف', sortable: false, render: what },
      { key: 'target', label: 'برای', sortable: false, render: target },
      { key: 'min_qty', label: 'شرط', render: r => [r.min_qty > 0 && `از ${fmt.qty(r.min_qty)} عدد به بالا`, r.group_id && `گروه ${r.group_name}`].filter(Boolean).join('، ') },
      { key: 'from_date', label: 'تاریخ', render: period },
      { key: 'active', label: 'وضعیت', type: 'badge', render: r => badge(...state(r)) },
    ],
    actions: [
      { label: 'ویرایش', icon: 'edit', run: r => edit(r) },
      { label: 'خاموش کردن', icon: 'pause', show: r => r.active, run: r => turn(r, false) },
      { label: 'روشن کردن', icon: 'play', show: r => !r.active, run: r => turn(r, true) },
      { label: 'حذف', icon: 'trash', danger: true, show: r => !r.used && can('products.delete'), run: async r => {
        if (!await confirmBox(`تخفیف «${r.name}» حذف شود؟`, { danger: true, okLabel: 'حذف' })) return;
        await api.del(`${PATH}/${r.id}`); done('حذف شد.');
      } },
    ],
  });
  const turn = async (r, active) => { await api.put(`${PATH}/${r.id}`, { ...r, active }); done(active ? 'تخفیف روشن شد.' : 'تخفیف خاموش شد. فاکتورهای قبلی عوض نمی‌شوند.'); };

  function edit(r) {
    const requestId = newRequestId();
    const f = form([
      { name: 'name', label: 'نام تخفیف', required: true, value: r?.name, span: 'full', placeholder: 'مثلاً سه تا بخر، یکی رایگان', hint: 'کنار ردیف فاکتور دیده می‌شود' },
      { name: 'kind', label: 'نوع', type: 'select', required: true, value: r?.kind ?? 'percent', options: [{ value: 'percent', label: 'درصد' }, { value: 'amount', label: 'مبلغ ثابت از هر واحد' }, { value: 'free', label: 'چند تا بخر، چند تا رایگان' }] },
      { name: 'target', label: 'برای', type: 'select', required: true, value: r?.product_id ? 'product' : r?.brand_id ? 'brand' : r?.category_id ? 'category' : 'all', options: [{ value: 'all', label: 'همهٔ کالاها' }, { value: 'category', label: 'یک دسته' }, { value: 'brand', label: 'یک برند' }, { value: 'product', label: 'یک کالا' }] },
      { name: 'discount_rate', label: 'چند درصد؟', type: 'percent', required: true, value: r?.discount_rate || null, visible: v => v.kind === 'percent' },
      { name: 'amount', label: 'چه مبلغی؟', type: 'money', required: true, value: r?.amount || null, hint: 'از قیمت هر واحد اصلی کالا کم می‌شود', visible: v => v.kind === 'amount' },
      { name: 'buy_qty', label: 'تعداد خرید', type: 'qty', required: true, value: r?.buy_qty || null, visible: v => v.kind === 'free' },
      { name: 'free_qty', label: 'تعداد رایگان', type: 'qty', required: true, value: r?.free_qty || null, hint: 'هر دو باید در یک ردیف فاکتور باشند', visible: v => v.kind === 'free' },
      { name: 'min_qty', label: 'حداقل تعداد', type: 'qty', value: r?.min_qty || null, hint: 'خالی یعنی از یک عدد', visible: v => v.kind !== 'free' },
      { name: 'category_id', label: 'دسته', type: 'select', required: true, placeholder: 'انتخاب کنید', value: r?.category_id, options: categoryOptions(), hint: 'زیردسته‌ها را هم در بر می‌گیرد', visible: v => v.target === 'category' },
      { name: 'brand_id', label: 'برند', type: 'select', required: true, placeholder: 'انتخاب کنید', value: r?.brand_id, options: lookup('brands'), visible: v => v.target === 'brand' },
      { name: 'product_id', label: 'کالا', type: 'picker', required: true, search: searchProducts, placeholder: 'نام، کد یا بارکد', value: r?.product_id ? { id: r.product_id, label: r.product_name } : null, visible: v => v.target === 'product' },
      { name: 'group_id', label: 'گروه مشتری', type: 'select', placeholder: 'همهٔ مشتری‌ها', value: r?.group_id, options: lookup('customer_groups') },
      { name: 'from_date', label: 'از تاریخ', type: 'date', value: r?.from_date },
      { name: 'to_date', label: 'تا تاریخ', type: 'date', value: r?.to_date, hint: 'خالی یعنی بدون پایان', validate: (v, all) => v && all.from_date && v < all.from_date ? 'قبل از تاریخ شروع است.' : null },
    ]);
    modal({ title: r ? 'ویرایش تخفیف' : 'تخفیف جدید', width: 620, body: [f, r?.used ? h('p', { class: 'hint' }, 'با این تخفیف فاکتور ثبت شده است. فاکتورهای قبلی عوض نمی‌شوند.') : null], actions: [{ label: 'ذخیره', primary: true, run: async close => {
      if (!f.validate()) return;
      const { target: _, ...v } = f.values();
      await (r ? api.put(`${PATH}/${r.id}`, v, { requestId }) : api.post(PATH, v, { requestId }));
      close(); done('ذخیره شد.');
    } }, { label: 'انصراف' }] });
  }

  el.append(pageHead('تخفیف‌های خودکار', { sub: 'اگر چند تخفیف به یک ردیف برسد، فقط بهترین آن برای مشتری حساب می‌شود.', actions: [button('تخفیف جدید', { primary: true, icon: 'plus', onclick: () => edit() }), button('بازگشت به کالاها', { onclick: () => go('#/products') })] }), table);
}
